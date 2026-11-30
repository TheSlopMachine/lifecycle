package supervisor

import "github.com/TheSlopMachine/lifecycle/packaging"

type systemd struct {
	unit  string
	tools runner
}

func newSystemd(name string, tools runner) *systemd {
	return &systemd{unit: packaging.SystemdUnit(name), tools: tools}
}

func (service *systemd) Kind() Kind   { return KindSystemd }
func (service *systemd) Start() error { return service.tools.run("systemctl", "start", service.unit) }
func (service *systemd) Stop() error  { return service.tools.run("systemctl", "stop", service.unit) }
func (service *systemd) Restart() error {
	return service.tools.run("systemctl", "restart", service.unit)
}
func (service *systemd) Enable() error { return service.tools.run("systemctl", "enable", service.unit) }
func (service *systemd) Disable() error {
	return service.tools.run("systemctl", "disable", service.unit)
}

func (service *systemd) Enabled() (bool, error) {
	return service.tools.succeeds("systemctl", "is-enabled", "--quiet", service.unit)
}

func (service *systemd) Active() (bool, error) {
	return service.tools.succeeds("systemctl", "is-active", "--quiet", service.unit)
}

func (service *systemd) LogHint() string { return "journalctl -u " + service.unit }
