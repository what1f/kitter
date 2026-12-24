package jsrt

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/platform"
)

func TestPluginProxyEnv(t *testing.T) {
	if os.Getenv("KITTER_PRINT_PROXY") == "1" {
		fmt.Println(os.Getenv("https_proxy"), os.Getenv("HTTPS_PROXY"))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	platform.SetNetworkProxy("http://localhost:7890")
	defer platform.SetNetworkProxy("")
	for _, tc := range []struct{ bridge, explicit, want string }{
		{"", "", "http://localhost:7890"},
		{"http://localhost:1234", "", "http://localhost:1234"},
		{"http://localhost:1234", "http://localhost:5678", "http://localhost:5678"},
	} {
		env := map[string]string{"KITTER_PRINT_PROXY": "1"}
		if tc.explicit != "" {
			env["HTTPS_PROXY"] = tc.explicit
		}
		res, err := platform.RunCommandWithOptions(t.Context(), platform.CommandOptions{Name: exe, Args: []string{"-test.run=^TestPluginProxyEnv$"}, ExtraEnv: sanitizeExecEnv(env, tc.bridge)})
		if err != nil || !strings.Contains(string(res.Stdout), tc.want+" "+tc.want) {
			t.Fatalf("want %s: %s %v", tc.want, res.Stdout, err)
		}
	}
}
