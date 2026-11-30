package supervisor

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/TheSlopMachine/lifecycle/packaging"
)

type openRC struct {
	service string
	logPath string
	// root is the file system root of the runlevel directory.
	root  string
	tools runner
}

func newOpenRC(name, root string, tools runner) *openRC {
	return &openRC{service: packaging.OpenRCService(name), logPath: packaging.OpenRCLogPath(name), root: root, tools: tools}
}

func (service *openRC) Kind() Kind { return KindOpenRC }
func (service *openRC) Start() error {
	return service.tools.run("rc-service", service.service, "start")
}
func (service *openRC) Stop() error { return service.tools.run("rc-service", service.service, "stop") }
func (service *openRC) Restart() error {
	return service.tools.run("rc-service", service.service, "restart")
}
func (service *openRC) Enable() error {
	return service.tools.run("rc-update", "add", service.service, "default")
}
func (service *openRC) Disable() error {
	return service.tools.run("rc-update", "del", service.service, "default")
}

func (service *openRC) Enabled() (bool, error) {
	_, err := os.Stat(filepath.Join(service.root, "etc", "runlevels", "default", service.service))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (service *openRC) Active() (bool, error) {
	return service.tools.succeeds("rc-service", "--quiet", service.service, "status")
}

func (service *openRC) LogHint() string { return service.logPath }
