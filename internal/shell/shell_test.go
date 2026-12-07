package shell

import (
	"strings"
	"testing"
)

func TestShellHooksPreserveExistingHandlers(t *testing.T) {
	pwsh, err := InitScript(ShellPwsh, `C:\jdkm\current`, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pwsh, "_jdkm_prev_location_action") {
		t.Fatalf("expected pwsh script to preserve existing LocationChangedAction")
	}
	if !strings.Contains(pwsh, ".sdkmanrc") {
		t.Fatalf("expected pwsh autoload to check .sdkmanrc")
	}

	bash, err := InitScript(ShellBash, "/tmp/jdkm/current", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bash, "declare -p PROMPT_COMMAND") {
		t.Fatalf("expected bash script to support array PROMPT_COMMAND")
	}

	evalOut, err := EvalUse(ShellBash, "/tmp/jdkm/versions/temurin/21", "temurin@21")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(evalOut, "export JAVA_HOME='/tmp/jdkm/versions/temurin/21'") {
		t.Fatalf("unexpected bash EvalUse output:\n%s", evalOut)
	}
}
