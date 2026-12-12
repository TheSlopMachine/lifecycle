package main

import (
	"strings"
	"testing"

	"github.com/TheSlopMachine/lifecycle/lifecycletest"
)

func TestGreetDefaultAndConfigured(t *testing.T) {
	lifecycletest.NewSandbox(t, "greet")
	result := lifecycletest.Run(t, program(), "Ada")
	if result.Code != 0 || result.Output != "Hello, Ada\n" {
		t.Fatalf("greet Ada = %+v", result)
	}
	if set := lifecycletest.Run(t, program(), "config", "set", "greeting", "Hi"); set.Code != 0 {
		t.Fatalf("config set = %+v", set)
	}
	result = lifecycletest.Run(t, program())
	if result.Code != 0 || result.Output != "Hi, world\n" {
		t.Fatalf("greet = %+v", result)
	}
}

func TestGreetHasNoServerCommands(t *testing.T) {
	lifecycletest.NewSandbox(t, "greet")
	help := lifecycletest.Run(t, program(), "--help")
	if help.Code != 0 {
		t.Fatalf("help = %+v", help)
	}
	for _, absent := range []string{"serve", "daemon", "status", "update"} {
		if strings.Contains(help.Output, "\n  "+absent+" ") {
			t.Errorf("pure CLI help includes %q:\n%s", absent, help.Output)
		}
	}
}
