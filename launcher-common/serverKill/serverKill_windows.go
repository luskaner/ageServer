package serverKill

import (
	"crypto/tls"
	"net/http"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/process"
)

func Do(path string) error {
	// GHSA-p7g6-2gq9-353m: /shutdown now requires a loopback peer and the
	// shared token, so ask once over loopback with the token instead of
	// spraying every local interface address. When no token is available (the
	// server was not started by this launcher and minted none) the request is
	// skipped and the process fallback below still stops the server.
	if token := common.ShutdownToken(path); token != "" {
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		}
		client := &http.Client{
			Transport: tr,
			Timeout:   time.Second,
		}
		req, err := http.NewRequest("POST", "https://127.0.0.1/shutdown", nil)
		if err == nil {
			req.Header.Set(common.ShutdownTokenHeader, token)
			req.Header.Set("Content-Type", "")
			req.Header.Set("User-Agent", common.UserAgent())
			//goland:noinspection ALL
			resp, err := client.Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
		}
	}
	pid, proc, err := process.Process(path)
	if err != nil {
		return err
	} else if proc == nil {
		return nil
	}
	if process.WaitForProcess(proc, new(2*time.Second)) {
		return nil
	}
	if err = process.KillPidProc(pid, proc); err != nil {
		return err
	}
	return nil
}
