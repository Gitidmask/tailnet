package runtime

import (
	"fmt"
	"net/netip"

	"github.com/metacubex/tailscale/ipn"
	"github.com/metacubex/tailscale/ipn/ipnstate"

	"github.com/Gitidmask/tailnet/core/internal/config"
)

func BuildPrefs(cfg config.Config, status *ipnstate.Status) (*ipn.MaskedPrefs, error) {
	if err := config.ValidateExitNode(cfg.ExitNode); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidExitNode, err)
	}
	prefs := &ipn.MaskedPrefs{
		RouteAllSet:               true,
		ExitNodeAllowLANAccessSet: true,
		ExitNodeIDSet:             true,
		ExitNodeIPSet:             true,
		AutoExitNodeSet:           true,
	}
	prefs.RouteAll = cfg.AcceptRoutes
	prefs.ExitNodeAllowLANAccess = cfg.ExitNodeAllowLANAccess
	prefs.ExitNodeID = ""
	prefs.ExitNodeIP = netip.Addr{}
	prefs.AutoExitNode = ""

	if cfg.ExitNode == "" {
		return prefs, nil
	}
	if autoExitNode, ok := ipn.ParseAutoExitNodeString(cfg.ExitNode); ok {
		prefs.AutoExitNode = autoExitNode
		return prefs, nil
	}
	if status == nil {
		return nil, fmt.Errorf("%w: cannot resolve exit node %q without Tailscale status", ErrInvalidExitNode, cfg.ExitNode)
	}
	if err := prefs.SetExitNodeIP(cfg.ExitNode, status); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidExitNode, err)
	}
	return prefs, nil
}
