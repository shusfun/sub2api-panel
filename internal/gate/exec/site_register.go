// Package exec implements site-side Gate command executors for configuration
// template checks, transactional configuration apply, upgrades, and rollbacks.
package exec

import (
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
)

// SiteExecutorDeps supplies local site adapters for configuration and upgrade executors.
// Credentials (admin API keys, DB passwords) stay strictly inside these local adapters
// and are never serialized back to the center.
type SiteExecutorDeps struct {
	Settings       AdminSettingsClient
	UpgradeRunner  UpgradeRunner
	DeployFS       DeploymentFS
	DetectOptions  DetectOptions
	CurrentVersion func() string
}

// RegisterSiteExecutors binds site.config_check, site.config_apply, site.upgrade,
// and site.rollback onto agent.
func RegisterSiteExecutors(agent *gate.Agent, deps SiteExecutorDeps) {
	if agent == nil {
		return
	}
	if deps.DeployFS == nil {
		deps.DeployFS = OSDeploymentFS{}
	}
	agent.RegisterExecutor(fleetproto.CommandSiteConfigCheck, newConfigCheckExecutor(deps.Settings))
	agent.RegisterExecutor(fleetproto.CommandSiteConfigApply, newConfigApplyExecutor(deps.Settings))
	agent.RegisterExecutor(fleetproto.CommandSiteUpgrade, newSiteUpgradeExecutor(deps))
	agent.RegisterExecutor(fleetproto.CommandSiteRollback, newSiteRollbackExecutor(deps))
}
