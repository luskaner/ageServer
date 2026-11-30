package launcher

import (
	"os"
	"slices"
	"strings"

	"github.com/knadh/koanf/parsers/toml/v2"
	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executables"
	"github.com/spf13/pflag"
)

// Source is the layer a setting's effective value came from.
//
// It is asked of a run, not of a single file: the layers are applied in a fixed
// order — defaults, then the first config file that exists, then the
// environment, then the flags — and a screen that shows the configuration
// without saying which layer won leaves the one question a surprising run raises
// unanswered.
type Source string

const (
	// SourceDefault is the value the launcher ships with, untouched.
	SourceDefault Source = "default"
	// SourceEnv is an AGE_LANSERVER_LAUNCHER_* variable.
	SourceEnv Source = "env"
	// SourceFile is one of the config files the run read.
	SourceFile Source = "file"
	// SourceFlag is an argument this run was given.
	SourceFlag Source = "flag"
)

// envPrefix is the prefix the configuration layers use for the environment,
// spelled exactly as the loader spells it: the program name and the frontend,
// upper-cased, with an underscore between them and after.
func envPrefix() string {
	return strings.ToUpper(common.Name+"_"+executables.Launcher) + "_"
}

// SettingSources reports where the effective value of every setting came from.
//
// A key that no layer set is not in the map: its value is the zero one, and a
// caller that shows settings has a default of its own for that. The map is keyed
// by the configuration key the layers use (`Config.CanAddHost`), which is the one
// name a caller can match against the struct.
func SettingSources(fs *pflag.FlagSet, loaded Loaded) map[string]Source {
	sources := make(map[string]Source)
	set := func(keys []string, source Source) {
		for _, key := range keys {
			sources[key] = source
		}
	}
	// In layer order, so that each one overwrites the one below it: that is the
	// same order the loader applies them in, and the reason a file and a flag
	// can disagree and both be right. The environment sits above the file, so a
	// variable set for this invocation is what the screen reports as the winner.
	set(flattenKeys(defaultLayers()), SourceDefault)
	for _, path := range loaded.FilesToPrint {
		set(fileKeys(path), SourceFile)
	}
	set(envKeys(), SourceEnv)
	if fs != nil {
		fs.Visit(func(flag *pflag.Flag) {
			key := flag.Name
			if binding, ok := flagBindings()[key]; ok {
				key = binding
			}
			sources[key] = SourceFlag
		})
	}
	return sources
}

// SettingOrigin names where the effective value of one setting was decided, in
// the words a screen can print: the argument, the variable, the file or the
// built-in defaults.
//
// SettingSources answers which layer won, which is the question a screen asks
// about a value it is showing. This answers the question the person reading it
// asks next — where do I change it — and it is the half that matters for a value
// a configuration file cannot fix: a variable or an argument outranks the file,
// so editing it changes nothing.
func SettingOrigin(key string, fs *pflag.FlagSet, loaded Loaded) string {
	switch SettingSources(fs, loaded)[key] {
	case SourceFlag:
		return "the argument --" + flagName(key)
	case SourceEnv:
		return "the environment variable " + envName(key)
	case SourceFile:
		if path := fileOf(key, loaded); path != "" {
			return "the file " + path
		}
		return "a configuration file"
	case SourceDefault:
		return "the built-in defaults"
	}
	return ""
}

// flagName is the argument that writes one key: the flag its binding names, or
// the key itself for an option that is named after the setting it fills.
func flagName(key string) string {
	for name, binding := range flagBindings() {
		if binding == key {
			return name
		}
	}
	return key
}

// envName is the variable that sets one key, spelled the way the loader reads
// it: the transform envKeys undoes, applied the other way round. The scan of the
// environment comes first so the name reported is the one that exists, exactly
// as it was written.
func envName(key string) string {
	prefix := envPrefix()
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, prefix) && strings.ReplaceAll(name[len(prefix):], "_", ".") == key {
			return name
		}
	}
	// The name a person would have to write: the loader matches the key as it is
	// spelled, with dots where the variable has underscores.
	return prefix + strings.ReplaceAll(key, ".", "_")
}

// fileOf is the file that last set one key: the game file is applied over the
// main one, so a key both files carry is decided by the game's.
func fileOf(key string, loaded Loaded) string {
	files := loaded.FilesToPrint
	for _, file := range slices.Backward(files) {
		if slices.Contains(fileKeys(file), key) {
			return file
		}
	}
	return ""
}

// flattenKeys lists the leaf keys of a nested map, as the loader names them
// (`Server.Api.Host`). A map is a level, not a value.
func flattenKeys(values map[string]any, prefix ...string) []string {
	var keys []string
	for name, value := range values {
		path := append(prefix, name)
		nested, isMap := value.(map[string]any)
		if !isMap {
			keys = append(keys, strings.Join(path, "."))
			continue
		}
		keys = append(keys, flattenKeys(nested, path...)...)
	}
	return keys
}

// fileKeys is the set of keys one config file sets.
//
// The file is read again instead of remembered during the load: what a screen
// needs is the answer per key, and keeping every layer's key set alive for the
// whole run to answer one question would be the more expensive half of it.
func fileKeys(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	values, err := toml.Parser().Unmarshal(raw)
	if err != nil {
		return nil
	}
	return flattenKeys(values)
}

// envKeys is the set of keys the environment sets, matching the transform the
// loader applies: the prefix is stripped and every underscore becomes a dot. The
// comparison is case-sensitive, as the loader's is: a variable whose key does
// not match a setting is one the loader ignores, and reporting it as the source
// of a value the run never took would be worse than saying nothing.
func envKeys() []string {
	prefix := envPrefix()
	var keys []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, prefix) {
			continue
		}
		name, _, _ := strings.Cut(entry, "=")
		keys = append(keys, strings.ReplaceAll(name[len(prefix):], "_", "."))
	}
	return keys
}
