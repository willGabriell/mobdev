package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// configFile é o mobdev.yaml procurado no diretório atual (raiz do projeto alvo).
const configFile = "mobdev.yaml"

// fileConfig são os valores padrão do mobdev.yaml. Flags passadas na linha de comando têm prioridade.
type fileConfig struct {
	Port       int    `yaml:"port"`
	ProxyPort  int    `yaml:"proxyPort"`
	Tunnel     bool   `yaml:"tunnel"`
	TunnelName string `yaml:"tunnelName"`
	Hostname   string `yaml:"hostname"`
	KeepCSP    bool   `yaml:"keepCsp"`
	AllowEval  bool   `yaml:"allowEval"`
}

func loadConfig(path string) (*fileConfig, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c fileConfig
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s inválido: %w", path, err)
	}
	return &c, nil
}

// applyConfig preenche o que não veio por flag com os valores do mobdev.yaml.
func applyConfig(cmd *cobra.Command, o *startOpts, path string) error {
	c, err := loadConfig(path)
	if err != nil || c == nil {
		return err
	}
	unset := func(name string) bool { return !cmd.Flags().Changed(name) }
	o.targetPort = c.Port
	if c.ProxyPort != 0 && unset("proxy-port") {
		o.proxyPort, o.proxyPortSet = c.ProxyPort, true
	}
	if unset("tunnel") {
		o.tunnel = o.tunnel || c.Tunnel
	}
	if c.TunnelName != "" && unset("tunnel-name") {
		o.tunnelName = c.TunnelName
	}
	if c.Hostname != "" && unset("hostname") {
		o.hostname = c.Hostname
	}
	if unset("keep-csp") {
		o.keepCSP = o.keepCSP || c.KeepCSP
	}
	if unset("allow-eval") {
		o.allowEval = o.allowEval || c.AllowEval
	}
	return nil
}
