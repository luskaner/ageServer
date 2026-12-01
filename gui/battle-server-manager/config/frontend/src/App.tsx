import React, { useEffect, useRef, useState } from "react";
import {
  ActionIcon,
  AppShell,
  Badge,
  Box,
  Burger,
  Button,
  Center,
  Group,
  Menu,
  Modal,
  NavLink,
  Paper,
  ScrollArea,
  SimpleGrid,
  Stack,
  Text,
  Tooltip,
  UnstyledButton,
} from "@mantine/core";
import { useDisclosure, useMediaQuery } from "@mantine/hooks";
import {
  IconCertificate,
  IconChevronDown,
  IconChevronRight,
  IconDeviceFloppy,
  IconFileText,
  IconFolder,
  IconFolderOpen,
  IconId,
  IconNetwork,
  IconRefresh,
  IconServer,
  IconTerminal2,
} from "@tabler/icons-react";
import { Events } from "@wailsio/runtime";
import {
  AppBrand,
  InfoBar,
  IssueSummary,
  LoadingOverlay,
  WINUI_NAV_ITEM_CLASS,
  WINUI_NAV_ITEM_CSS,
  WINUI_NAV_ITEM_STYLES,
} from "@ageserver/ui";
import {
  ConfigService,
  SystemService,
} from "../bindings/github.com/luskaner/ageServer/gui/battle-server-manager/config";
import { Editor } from "./components/Editor";
import { SECTION_LABELS, SECTION_SUBTITLES, SectionKey, labelFor, sectionForField } from "./labels";
import type { Config, Document, GameDocument, Info, ValidationError } from "./types";
import { baseName, normalizeDocument } from "./types";

const SECTION_ITEMS: { key: SectionKey; label: string; icon: React.ReactNode }[] = [
  { key: "identity", label: SECTION_LABELS.identity, icon: <IconId size={18} stroke={1.6} /> },
  { key: "network", label: SECTION_LABELS.network, icon: <IconNetwork size={18} stroke={1.6} /> },
  {
    key: "certificates",
    label: SECTION_LABELS.certificates,
    icon: <IconCertificate size={18} stroke={1.6} />,
  },
  {
    key: "executable",
    label: SECTION_LABELS.executable,
    icon: <IconTerminal2 size={18} stroke={1.6} />,
  },
  { key: "ports", label: SECTION_LABELS.ports, icon: <IconServer size={18} stroke={1.6} /> },
];

const DIALOG_CLASS_NAMES = {
  content: "app-modal-content",
  header: "app-modal-header",
  title: "app-modal-title",
};
const DIALOG_OVERLAY_PROPS = { backgroundOpacity: 0.6, blur: 2 };

function failureText(failure: unknown): string {
  return failure instanceof Error ? failure.message : String(failure);
}

function gameOf(games: Info[], gameID: string): Info | undefined {
  return games.find((entry) => entry.id === gameID);
}

export default function App() {
  const [games, setGames] = useState<Info[]>([]);
  const [documents, setDocuments] = useState<GameDocument[]>([]);
  const [document, setDocument] = useState<Document | null>(null);
  const [config, setConfig] = useState<Config | null>(null);
  const [initial, setInitial] = useState("");
  const [issues, setIssues] = useState<ValidationError[]>([]);
  const [section, setSection] = useState<SectionKey>("identity");
  const [highlight, setHighlight] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [closePrompt, setClosePrompt] = useState(false);
  const [pending, setPending] = useState<(() => void) | null>(null);
  const [overwritePrompt, setOverwritePrompt] = useState(false);
  const [navbarOpened, navbarHandlers] = useDisclosure(true);
  const [overlayNavbarOpened, overlayNavbarHandlers] = useDisclosure(false);
  const isNarrowWindow = useMediaQuery("(max-width: 47.99375em)");
  const sidebarOpened = isNarrowWindow ? overlayNavbarOpened : navbarOpened;
  const toggleSidebar = isNarrowWindow ? overlayNavbarHandlers.toggle : navbarHandlers.toggle;
  const validated = useRef("");
  const highlightTimer = useRef<number | null>(null);

  const dirty = Boolean(document && config && (document.new || JSON.stringify(config) !== initial));
  const errors = issues.filter((issue) => issue.severity === "error");
  const warnings = issues.filter((issue) => issue.severity === "warning");
  const game = document ? gameOf(games, document.game) : undefined;

  const loadDocument = (raw: unknown) => {
    const next = normalizeDocument(raw as Parameters<typeof normalizeDocument>[0]);
    if (!next) return;
    const nextInitial = JSON.stringify(next.config);
    setDocument(next);
    setConfig(next.config);
    setInitial(nextInitial);
    setIssues(next.validationErrors);
    validated.current = nextInitial;
    setSection("identity");
    setHighlight(null);
    setError(null);
    setLoadError(null);
    if (isNarrowWindow) overlayNavbarHandlers.close();
  };

  useEffect(() => {
    void (async () => {
      try {
        const [nextGames, nextDocuments] = await Promise.all([
          ConfigService.Games(),
          ConfigService.GameDocuments(),
        ]);
        setGames(nextGames ?? []);
        setDocuments(nextDocuments ?? []);
      } catch (failure) {
        setLoadError(failureText(failure));
      }
      try {
        const startup = await ConfigService.OpenStartup();
        if (startup) loadDocument(startup);
      } catch (failure) {
        setLoadError(failureText(failure));
      }
    })();
  }, []);

  // Live validation asks Go for the same rules the save path enforces. The
  // debounce keeps typing from launching a round trip per keystroke.
  useEffect(() => {
    if (!document || !config) return;
    const snapshot = JSON.stringify(config);
    if (snapshot === validated.current) return;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next = await ConfigService.Validate(document.game, config, document.path);
          setIssues(next ?? []);
          validated.current = snapshot;
        } catch (failure) {
          setError(failureText(failure));
        }
      })();
    }, 250);
    return () => window.clearTimeout(timer);
  }, [config, document?.game, document?.path]);

  useEffect(() => {
    void ConfigService.SetDirty(dirty).catch((failure) => setError(failureText(failure)));
  }, [dirty]);

  // The native handler only emits this after it has blocked a close for
  // unsaved changes. Asking here is enough; a clean document never gets here.
  useEffect(() => {
    return Events.On("close-requested", () => setClosePrompt(true));
  }, [dirty]);

  useEffect(() => {
    return Events.On("files-dropped", (event) => {
      const files = (event.data as { files?: string[] } | undefined)?.files ?? [];
      const path = files[0];
      if (!path) return;
      guard(() => void openDropped(path));
    });
  }, [dirty, document]);

  useEffect(() => {
    if (!document) {
      window.document.title = "Battle Server Manager Configurator";
      return;
    }
    const gameName = game?.name ?? document.game;
    window.document.title = `${gameName} — Battle Server Manager Configurator`;
  }, [document?.game, game?.name]);

  const guard = (action: () => void) => {
    if (dirty) setPending(() => action);
    else action();
  };

  const withBusy = async <T,>(label: string, action: () => Promise<T>): Promise<T> => {
    setBusy(label);
    try {
      return await action();
    } finally {
      setBusy(null);
    }
  };

  const openGame = async (entry: GameDocument) => {
    setLoadError(null);
    try {
      const next = await withBusy(
        entry.exists ? "Opening configuration…" : "Creating configuration…",
        () => (entry.exists ? ConfigService.OpenGame(entry.game.id) : ConfigService.CreateGame(entry.game.id)),
      );
      loadDocument(next);
    } catch (failure) {
      setLoadError(failureText(failure));
    }
  };

  const openFile = async () => {
    try {
      const path = await ConfigService.SelectFile();
      if (!path) return;
      loadDocument(await withBusy("Opening configuration…", () => ConfigService.OpenPath(path)));
    } catch (failure) {
      setLoadError(failureText(failure));
    }
  };

  const openDropped = async (path: string) => {
    try {
      loadDocument(await withBusy("Opening configuration…", () => ConfigService.OpenPath(path)));
    } catch (failure) {
      if (document) setError(failureText(failure));
      else setLoadError(failureText(failure));
    }
  };

  const reload = async () => {
    if (!document || !document.path) return;
    try {
      loadDocument(await withBusy("Reloading configuration…", () => ConfigService.OpenPath(document.path)));
    } catch (failure) {
      setError(failureText(failure));
    }
  };

  const backToLoad = () => {
    setDocument(null);
    setConfig(null);
    setInitial("");
    setIssues([]);
    setError(null);
    setHighlight(null);
    setSection("identity");
  };

  const save = async (force = false, destination?: string) => {
    if (!document || !config) return false;
    const path = destination ?? document.path;
    setSaving(true);
    setError(null);
    try {
      const saved = await ConfigService.Save(path, document.game, config, document.content, force);
      loadDocument(saved);
      setOverwritePrompt(false);
      return true;
    } catch (failure) {
      const message = failureText(failure);
      if (message.includes("changed on disk")) {
        setOverwritePrompt(true);
      } else {
        setError(message);
      }
      return false;
    } finally {
      setSaving(false);
    }
  };

  const saveAs = async () => {
    if (!document) return;
    try {
      const path = await ConfigService.SelectSaveDestination(document.suggestedName);
      if (!path) return;
      await save(false, path);
    } catch (failure) {
      setError(failureText(failure));
    }
  };

  const saveAndThen = async (action: () => void) => {
    if (await save()) action();
  };

  const selectIssue = (field: string) => {
    setSection(sectionForField(field));
    setHighlight(field);
    if (highlightTimer.current !== null) window.clearTimeout(highlightTimer.current);
    highlightTimer.current = window.setTimeout(() => setHighlight(null), 2600);
    if (isNarrowWindow) overlayNavbarHandlers.close();
  };

  const fileName = document ? baseName(document.path || document.suggestedName) : "";
  const activeLabel = document ? SECTION_LABELS[section] : "Games";
  const activeSubtitle = document
    ? SECTION_SUBTITLES[section]
    : "Choose a game configuration to edit, or open an existing file.";

  const closePromptDialog = (
    <Modal
      opened={closePrompt}
      onClose={() => setClosePrompt(false)}
      title="Save changes before closing?"
      centered
      size="sm"
      classNames={DIALOG_CLASS_NAMES}
      overlayProps={DIALOG_OVERLAY_PROPS}
    >
      <Stack gap="md">
        <Text size="sm">This document has changes that have not been saved.</Text>
        <Group justify="flex-end">
          <Button variant="light" onClick={() => setClosePrompt(false)}>
            Cancel
          </Button>
          <Button
            color="red"
            onClick={() => {
              setClosePrompt(false);
              void SystemService.CloseWindow();
            }}
          >
            Discard
          </Button>
          <Button
            disabled={errors.length > 0 || saving}
            onClick={() =>
              void saveAndThen(() => {
                setClosePrompt(false);
                void SystemService.CloseWindow();
              })
            }
          >
            Save
          </Button>
        </Group>
      </Stack>
    </Modal>
  );

  const discardDialog = (
    <Modal
      opened={pending !== null}
      onClose={() => setPending(null)}
      title="Discard unsaved changes?"
      centered
      size="sm"
      classNames={DIALOG_CLASS_NAMES}
      overlayProps={DIALOG_OVERLAY_PROPS}
    >
      <Stack gap="md">
        <Text size="sm">This document has changes that have not been saved.</Text>
        <Group justify="flex-end">
          <Button variant="light" onClick={() => setPending(null)}>
            Cancel
          </Button>
          <Button
            color="red"
            onClick={() => {
              const run = pending;
              setPending(null);
              run?.();
            }}
          >
            Discard
          </Button>
          <Button
            disabled={errors.length > 0 || saving}
            onClick={() => {
              const run = pending;
              void saveAndThen(() => {
                setPending(null);
                run?.();
              });
            }}
          >
            Save
          </Button>
        </Group>
      </Stack>
    </Modal>
  );

  return (
    <>
      <AppShell
        header={{ height: 64 }}
        navbar={{
          width: 240,
          breakpoint: "sm",
          collapsed: { mobile: !overlayNavbarOpened, desktop: !navbarOpened },
        }}
        padding="lg"
        style={{ paddingTop: "var(--app-shell-header-offset, 0rem)" }}
      >
        <AppShell.Header>
          <Group h="100%" px="md" justify="space-between" wrap="nowrap" gap="md">
            <Group gap="md" wrap="nowrap" style={{ flex: 1, minWidth: 0 }}>
              <Burger
                opened={sidebarOpened}
                onClick={toggleSidebar}
                size="sm"
                aria-label={sidebarOpened ? "Hide sidebar" : "Show sidebar"}
              />
              <Box style={{ minWidth: 0 }}>
                <Group gap="xs" wrap="nowrap">
                  <Text className="app-page-title">{activeLabel}</Text>
                  {dirty && (
                    <Badge size="xs" color="yellow" variant="light">
                      Unsaved
                    </Badge>
                  )}
                </Group>
                <Text size="xs" c="dimmed" truncate>
                  {activeSubtitle}
                </Text>
              </Box>
            </Group>
            <Group gap="md" wrap="nowrap" style={{ flexShrink: 0 }}>
              {document ? (
                <Button.Group>
                  <Button
                    leftSection={<IconDeviceFloppy size={16} />}
                    onClick={() => void save()}
                    disabled={errors.length > 0 || saving}
                  >
                    Save
                  </Button>
                  <Menu position="bottom-end" width={190}>
                    <Menu.Target>
                      <Button
                        px={8}
                        aria-label="More save options"
                        disabled={errors.length > 0 || saving}
                      >
                        <IconChevronDown size={16} />
                      </Button>
                    </Menu.Target>
                    <Menu.Dropdown>
                      <Menu.Item leftSection={<IconDeviceFloppy size={16} />} onClick={() => void saveAs()}>
                        Save as…
                      </Menu.Item>
                      {!document.new && (
                        <Menu.Item
                          leftSection={<IconRefresh size={16} />}
                          onClick={() => guard(() => void reload())}
                        >
                          Reload from disk
                        </Menu.Item>
                      )}
                    </Menu.Dropdown>
                  </Menu>
                </Button.Group>
              ) : (
                <Button
                  leftSection={<IconFolderOpen size={16} />}
                  variant="default"
                  onClick={() => void openFile()}
                >
                  Open file…
                </Button>
              )}
            </Group>
          </Group>
        </AppShell.Header>

        <AppShell.Navbar
          style={
            isNarrowWindow
              ? {
                  width: 240,
                  background: "color-mix(in srgb, var(--mantine-color-default) 90%, transparent)",
                  backdropFilter: "blur(28px) saturate(150%)",
                  boxShadow: "var(--mantine-shadow-md)",
                }
              : undefined
          }
        >
          <style>{WINUI_NAV_ITEM_CSS}</style>
          <AppShell.Section px={20} pt="sm" pb={2}>
            <AppBrand product="Battle Server Manager" />
          </AppShell.Section>
          <AppShell.Section grow component={ScrollArea} px={12} py="sm">
            {document ? (
              SECTION_ITEMS.map((item) => (
                <NavLink
                  key={item.key}
                  label={item.label}
                  leftSection={item.icon}
                  active={section === item.key}
                  onClick={() => {
                    setSection(item.key);
                    if (isNarrowWindow) overlayNavbarHandlers.close();
                  }}
                  className={WINUI_NAV_ITEM_CLASS}
                  styles={WINUI_NAV_ITEM_STYLES}
                />
              ))
            ) : (
              <NavLink
                label="Games"
                leftSection={<IconServer size={18} stroke={1.6} />}
                active
                className={WINUI_NAV_ITEM_CLASS}
                styles={WINUI_NAV_ITEM_STYLES}
              />
            )}
          </AppShell.Section>
          <AppShell.Section px={12} py="xs">
            <Group gap={8} wrap="nowrap">
              <Box
                w={8}
                h={8}
                bg={dirty ? "yellow" : "teal"}
                style={{ borderRadius: 999, flexShrink: 0 }}
              />
              <Text
                size="xs"
                c="dimmed"
                truncate
                style={{ flex: 1 }}
                title={document?.path || document?.suggestedName}
              >
                {document
                  ? `${game?.name ?? document.game} · ${document.new ? "new configuration" : fileName}`
                  : `${documents.length} game documents`}
              </Text>
              {document && (
                <>
                  <Tooltip label="Open another configuration file" withArrow openDelay={400}>
                    <ActionIcon
                      variant="subtle"
                      size="sm"
                      onClick={() => guard(backToLoad)}
                      aria-label="Open another configuration file"
                    >
                      <IconFolderOpen size={15} stroke={1.6} />
                    </ActionIcon>
                  </Tooltip>
                  <Tooltip label="Show in folder" withArrow openDelay={400}>
                    <ActionIcon
                      variant="subtle"
                      size="sm"
                      onClick={() => void SystemService.Reveal(document.path)}
                      aria-label="Show configuration in folder"
                    >
                      <IconFolder size={15} stroke={1.6} />
                    </ActionIcon>
                  </Tooltip>
                </>
              )}
            </Group>
          </AppShell.Section>
        </AppShell.Navbar>

        <AppShell.Main
          style={{
            paddingTop: "var(--app-shell-padding, 1.5rem)",
            height: "calc(100dvh - var(--app-shell-header-offset, 4rem))",
            minHeight: 0,
            overflowX: "hidden",
            overflowY: "auto",
          }}
        >
          {document && config ? (
            <Stack gap="md" maw={1080}>
              <InfoBar severity="info">
                Region and name uniqueness and port availability are checked by the manager when the
                battle server starts; this editor checks the document itself.
              </InfoBar>
              {error && <InfoBar severity="error">{error}</InfoBar>}
              {errors.length > 0 && (
                <IssueSummary tone="error" issues={errors} labelFor={labelFor} onSelect={selectIssue} />
              )}
              {warnings.length > 0 && (
                <IssueSummary
                  tone="warning"
                  issues={warnings}
                  labelFor={labelFor}
                  onSelect={selectIssue}
                />
              )}
              <Editor
                section={section}
                gameID={document.game}
                config={config}
                issues={issues}
                highlight={highlight}
                onChange={setConfig}
                onBrowseExecutable={() => ConfigService.SelectExecutable()}
                onBrowseCertificates={() => ConfigService.SelectFolder()}
              />
            </Stack>
          ) : (
            <Stack gap="md" maw={1080}>
              <Box>
                <Text size="sm" fw={600}>
                  Game configurations
                </Text>
                <Text size="xs" c="dimmed" mt={2}>
                  Each game has its own config.&lt;game&gt;.toml. Edit the existing file or create one
                  from the manager template.
                </Text>
              </Box>
              {loadError && <InfoBar severity="error">{loadError}</InfoBar>}
              {error && <InfoBar severity="error">{error}</InfoBar>}
              <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="sm">
                {documents.map((entry) => (
                  <UnstyledButton
                    key={entry.game.id}
                    onClick={() => void openGame(entry)}
                    style={{ textAlign: "left", width: "100%" }}
                  >
                    <Paper withBorder radius="md" p="md" className="app-card">
                    <Group wrap="nowrap" justify="space-between" gap="md">
                      <Group wrap="nowrap" gap="md" style={{ minWidth: 0 }}>
                        <Center
                          w={32}
                          h={32}
                          style={{
                            borderRadius: 4,
                            background: "color-mix(in srgb, var(--mantine-color-text) 7%, transparent)",
                            flexShrink: 0,
                          }}
                        >
                          <IconFileText size={17} stroke={1.5} color="var(--mantine-color-dimmed)" />
                        </Center>
                        <Box style={{ minWidth: 0 }}>
                          <Text size="sm" fw={600} truncate>
                            {entry.game.name}
                          </Text>
                          <Text size="xs" c="dimmed" truncate>
                            {entry.exists ? "Edit configuration" : "Create configuration"}
                          </Text>
                          <Text size="xs" c="dimmed" truncate title={entry.path}>
                            {baseName(entry.path)}
                          </Text>
                        </Box>
                      </Group>
                      <IconChevronRight size={18} stroke={1.6} style={{ flexShrink: 0 }} />
                    </Group>
                    </Paper>
                  </UnstyledButton>
                ))}
              </SimpleGrid>
              {documents.length === 0 && (
                <Text size="sm" c="dimmed">
                  No game catalog was loaded.
                </Text>
              )}
            </Stack>
          )}
        </AppShell.Main>
      </AppShell>

      <LoadingOverlay opened={busy !== null} label={busy ?? undefined} />
      {discardDialog}
      {closePromptDialog}

      <Modal
        opened={overwritePrompt}
        onClose={() => setOverwritePrompt(false)}
        title="The file changed on disk"
        centered
        size="sm"
        classNames={DIALOG_CLASS_NAMES}
        overlayProps={DIALOG_OVERLAY_PROPS}
      >
        <Stack gap="md">
          <Text size="sm">
            This configuration was changed by another program after it was opened. Saving now would
            overwrite those changes.
          </Text>
          <Group justify="flex-end">
            <Button variant="light" onClick={() => setOverwritePrompt(false)}>
              Cancel
            </Button>
            <Button color="red" onClick={() => void save(true)}>
              Overwrite
            </Button>
          </Group>
        </Stack>
      </Modal>
    </>
  );
}
