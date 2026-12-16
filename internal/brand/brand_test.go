package brand_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/brand"
)

func TestEnvPrefixFollowsName(t *testing.T) {
	want := strings.ToUpper(strings.ReplaceAll(brand.Name, "-", "_")) + "_"
	if brand.EnvPrefix != want {
		t.Fatalf("EnvPrefix = %q, want %q", brand.EnvPrefix, want)
	}
}

func TestAPIGroupIsADNSName(t *testing.T) {
	if !strings.Contains(brand.APIGroup, ".") || strings.ToLower(brand.APIGroup) != brand.APIGroup {
		t.Fatalf("APIGroup %q must be a lower-case DNS name", brand.APIGroup)
	}
}

func TestAPIGroupIsTheSharedPublicOne(t *testing.T) {
	if brand.APIGroup != "console.szymonrychu.github.io" {
		t.Fatalf("APIGroup = %q", brand.APIGroup)
	}
}

func TestVersionDefaultsToSomething(t *testing.T) {
	if brand.Version == "" {
		t.Fatal("Version is empty")
	}
}

// The service name, API group and env prefix live in package brand only:
// no other Go source may spell them as a literal.
func TestBrandIsTheOnlyPlaceForTheNames(t *testing.T) {
	root := filepath.Join("..", "..")
	literals := []string{`"` + brand.Name + `"`, brand.APIGroup, brand.EnvPrefix}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "brand" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// controller-gen reads the group from a +groupName marker in this file;
		// a test in api/v1alpha1 pins that it equals brand.APIGroup.
		if filepath.ToSlash(path) == "../../api/v1alpha1/groupversion_info.go" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, l := range literals {
			if strings.Contains(string(b), l) {
				t.Errorf("%s spells %s: use package brand", path, l)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
