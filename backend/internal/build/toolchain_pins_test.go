package build

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// install.sh and scripts/arvedeploy-toolchain both pin Go and Node.js; a
// version bump must change both or hosts end up with two different toolchains.
func TestToolchainPinsMatchInstaller(t *testing.T) {
	scripts := filepath.Join(filepath.Dir(helperScriptPath(t)))
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(scripts, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	installer, helper := read("install.sh"), read("arvedeploy-toolchain")
	for _, key := range []string{"GO_VERSION_PIN", "NODE_VERSION_PIN"} {
		re := regexp.MustCompile(key + `="([^"]+)"`)
		a, b := re.FindStringSubmatch(installer), re.FindStringSubmatch(helper)
		if a == nil || b == nil || a[1] != b[1] {
			t.Errorf("%s differs: install.sh=%v toolchain=%v", key, a, b)
		}
	}
	for _, sha := range regexp.MustCompile(`sha="([0-9a-f]{64})"`).FindAllStringSubmatch(installer, -1) {
		if !regexp.MustCompile(sha[1]).MatchString(helper) {
			t.Errorf("installer checksum %s is not pinned in arvedeploy-toolchain", sha[1])
		}
	}
}
