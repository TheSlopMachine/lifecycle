package supervisor

import "github.com/TheSlopMachine/lifecycle/packaging"

// rc is a FreeBSD rc.d script. "start" refuses a service that is not
// enabled; the "one" commands do not.
type rc struct {
	service string
	tools   runner
}

func newRC(name string, tools runner) *rc {
	return &rc{service: packaging.RCService(name), tools: tools}
}

func (service *rc) Kind() Kind   { return KindRC }
func (service *rc) Start() error { return service.tools.run("service", service.service, "onestart") }
func (service *rc) Stop() error  { return service.tools.run("service", service.service, "onestop") }
func (service *rc) Restart() error {
	return service.tools.run("service", service.service, "onerestart")
}
func (service *rc) Enable() error  { return service.tools.run("service", service.service, "enable") }
func (service *rc) Disable() error { return service.tools.run("service", service.service, "disable") }

func (service *rc) Enabled() (bool, error) {
	return service.tools.succeeds("service", service.service, "enabled")
}

func (service *rc) Active() (bool, error) {
	return service.tools.succeeds("service", service.service, "onestatus")
}

func (service *rc) LogHint() string { return "/var/log/messages" }
