package server

import "github.com/MontFerret/ferret/v2/pkg/module"

const (
	defaultAddr       = "127.0.0.1:0"
	protocolVersion   = uint32(1)
	pluginSDKVersion  = "server/0.1.0"
	capabilityInvoke  = "invoke"
	capabilityHandles = "handles"
)

// Config configures a generic Ferret plugin protocol server.
type Config struct {
	Name         string
	Version      string
	Description  string
	Addr         string
	Capabilities []string
	Modules      []module.Module
}

func normalizeConfig(cfg Config) Config {
	if cfg.Addr == "" {
		cfg.Addr = defaultAddr
	}

	cfg.Capabilities = append([]string(nil), cfg.Capabilities...)
	cfg.Capabilities = append(cfg.Capabilities, capabilityInvoke, capabilityHandles)

	cfg.Modules = append([]module.Module(nil), cfg.Modules...)

	return cfg
}
