//go:build windows

package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/ivangurin/ccx/internal/config"
	"github.com/ivangurin/ccx/internal/models"
	"github.com/ivangurin/ccx/internal/pkg/jsonfile"
	"github.com/ivangurin/ccx/internal/provider"
)

// replaceSelf — swap the running binary and bring the daemon back: stop
// the daemon first (it runs this exact image), swap the image via
// swapImage (temp in the target dir, rename-aside with rollback, stale
// .old cleanup), then best-effort restart the daemon for the state.json
// provider — a live Claude Code session on a translated provider would
// stay dead until a manual restart otherwise. A failed restart does not
// fail the update: it comes back as a daemonNote and updateFlow prints
// the recovery hint. The daemon probe is runStop's shape (provider →
// ResolveDaemonPort → alive → Stop): one implementation of the port
// resolution and the shutdown ladder.
func replaceSelf(data []byte) error {
	p, err := provider.NewEnv()
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", config.ResolveDaemonPort(p.GetConfig(), 0))
	wasAlive := alive(base)
	if wasAlive {
		if err := p.GetDaemon().Stop(context.Background()); err != nil {
			return fmt.Errorf("update: stop the daemon first: %w", err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("update: executable: %w", err)
	}
	if err := swapImage(exe, data); err != nil {
		if wasAlive {
			// the daemon was stopped for the swap and stays down — the
			// error must tell the user how to bring it back (state.json's
			// provider; the literal placeholder when the state names none)
			return fmt.Errorf("%w — the daemon is stopped, run: ccx use %s to bring it back",
				err, stateProviderOrPlaceholder(p))
		}

		return err
	}
	if !wasAlive {
		// nothing was stopped — nothing to bring back
		return daemonNote{}
	}

	return restartAfterUpdate(p)
}

// stateProviderOrPlaceholder — the provider key the stopped daemon was
// serving, from state.json; the literal <provider> placeholder when the
// state is unreadable or names none (the recovery hint must stay a
// runnable command shape either way).
func stateProviderOrPlaceholder(p *provider.Provider) string {
	var state models.State
	if err := jsonfile.ReadJSON(p.GetConfig().StatePath(), &state); err == nil && state.Provider != "" {
		return state.Provider
	}

	return "<provider>"
}

// restartAfterUpdate — bring the daemon back after the swap, best-effort:
// the provider comes from state.json (the daemon was serving it), the port
// from the same resolution the switcher uses, daemon.debug from the
// providers.json block (the spawn flags' source); a direct-anthropic
// provider needs no daemon (the switcher's own rollback rule — settings
// .json points straight at its upstream). A failure is a daemonNote
// carrying the provider — updateFlow turns it into the recovery hint; the
// update itself already succeeded. An unreadable or provider-less state
// routes through stateProviderOrPlaceholder so the hint keeps a runnable
// command shape (ccx use <provider>) instead of a bare "did not restart"
// — the same rule the swap-failure path follows.
func restartAfterUpdate(p *provider.Provider) error {
	var state models.State
	if err := jsonfile.ReadJSON(p.GetConfig().StatePath(), &state); err != nil || state.Provider == "" {
		return daemonNote{failed: true, provider: stateProviderOrPlaceholder(p)}
	}
	providers, err := config.LoadProviders(p.GetConfig().ProvidersPath())
	if err != nil {
		return daemonNote{failed: true, provider: state.Provider}
	}
	if profile := providers.Providers.Get(state.Provider); profile == nil || profile.Protocol == models.ProtocolAnthropic {
		if profile == nil {
			// the state provider is gone from providers.json — the daemon
			// is down and needs a manual pick; the note carries the stale
			// key for the hint
			return daemonNote{failed: true, provider: state.Provider}
		}
		// direct profile: settings.json needs no daemon either way
		return daemonNote{}
	}
	port := config.ResolveDaemonPort(p.GetConfig(), 0)
	if err := p.GetDaemon().Restart(context.Background(), state.Provider, port, providers.DaemonDebug()); err != nil {
		return daemonNote{failed: true, provider: state.Provider}
	}

	return nil
}
