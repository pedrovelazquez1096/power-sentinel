package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"PUBLIC_URL": "http://192.168.100.50:8080/", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": "192.168.100.40:8006"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPPort != 8080 || c.PublicURL != "http://192.168.100.50:8080" {
		t.Errorf("port/url: %d %q", c.HTTPPort, c.PublicURL)
	}
	if c.OutageAfter != 30*time.Second || c.ShutdownAfter != 3*time.Minute || c.StartupGrace != 60*time.Second {
		t.Errorf("durations: %v %v %v", c.OutageAfter, c.ShutdownAfter, c.StartupGrace)
	}
	if c.StorageMaxWait != 3*time.Minute || c.StorageMargin != 30*time.Second {
		t.Errorf("storage durations: %v %v", c.StorageMaxWait, c.StorageMargin)
	}
	if want := []string{"192.168.100.40:8006"}; !reflect.DeepEqual(c.StorageWaitsFor, want) {
		t.Errorf("targets: %v", c.StorageWaitsFor)
	}
	if c.Location.String() != "UTC" {
		t.Errorf("location: %v", c.Location)
	}
	if c.StateFile != "/data/state.json" || c.UPSDir != "/var/run/ups-state" {
		t.Errorf("paths: %q %q", c.StateFile, c.UPSDir)
	}
	if !c.DryRunEmail {
		t.Error("DryRunEmail should be true")
	}
}

func TestLoadEmailRequiredUnlessDryRun(t *testing.T) {
	_, err := Load(env(map[string]string{"PUBLIC_URL": "http://x:8080"}))
	if err == nil || !strings.Contains(err.Error(), "EMAIL_FROM") {
		t.Fatalf("want EMAIL_FROM error, got %v", err)
	}
}

func TestLoadEmailToSplitsAndTrims(t *testing.T) {
	c, err := Load(env(map[string]string{
		"PUBLIC_URL": "http://x:8080", "STORAGE_WAITS_FOR": "pve:8006", "EMAIL_FROM": "f@x.com",
		"EMAIL_TO": "a@x.com, b@y.com", "AWS_REGION": "us-east-1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a@x.com", "b@y.com"}; !reflect.DeepEqual(c.EmailTo, want) {
		t.Errorf("EmailTo = %v", c.EmailTo)
	}
	if c.EmailFrom != "f@x.com" || c.AWSRegion != "us-east-1" {
		t.Errorf("from/region: %q %q", c.EmailFrom, c.AWSRegion)
	}
}

func TestLoadRejectsBadDuration(t *testing.T) {
	_, err := Load(env(map[string]string{"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "OUTAGE_AFTER": "soon"}))
	if err == nil || !strings.Contains(err.Error(), "OUTAGE_AFTER") {
		t.Fatalf("want OUTAGE_AFTER error, got %v", err)
	}
}

func TestLoadRejectsBadTarget(t *testing.T) {
	_, err := Load(env(map[string]string{"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": "192.168.100.40"}))
	if err == nil || !strings.Contains(err.Error(), "STORAGE_WAITS_FOR") {
		t.Fatalf("want STORAGE_WAITS_FOR error, got %v", err)
	}
}

func TestLoadRequiresStorageWaitsFor(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"unset":  {"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true"},
		"empty":  {"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": ""},
		"blank":  {"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": "  "},
		"commas": {"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": " , "},
	} {
		_, err := Load(env(m))
		if err == nil || !strings.Contains(err.Error(), "STORAGE_WAITS_FOR is required") {
			t.Errorf("%s: want STORAGE_WAITS_FOR required error, got %v", name, err)
		}
	}
}

func TestLoadSplitsTargets(t *testing.T) {
	c, err := Load(env(map[string]string{"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": "192.168.100.40:8006, vm:22"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"192.168.100.40:8006", "vm:22"}; !reflect.DeepEqual(c.StorageWaitsFor, want) {
		t.Errorf("targets = %v", c.StorageWaitsFor)
	}
}

func TestLoadRequiresPublicURL(t *testing.T) {
	_, err := Load(env(map[string]string{"DRY_RUN_EMAIL": "true"}))
	if err == nil || !strings.Contains(err.Error(), "PUBLIC_URL") {
		t.Fatalf("want PUBLIC_URL error, got %v", err)
	}
}

func TestLoadRejectsBadTZ(t *testing.T) {
	_, err := Load(env(map[string]string{"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "TZ": "Mars/Base"}))
	if err == nil || !strings.Contains(err.Error(), "TZ") {
		t.Fatalf("want TZ error, got %v", err)
	}
}

func TestLoadAllowsPortZero(t *testing.T) {
	base := map[string]string{"PUBLIC_URL": "http://x:8080", "DRY_RUN_EMAIL": "true", "STORAGE_WAITS_FOR": "pve:8006", "HTTP_PORT": "0"}
	c, err := Load(env(base))
	if err != nil || c.HTTPPort != 0 {
		t.Fatalf("port 0: %v %d", err, c.HTTPPort)
	}
	base["HTTP_PORT"] = "70000"
	if _, err := Load(env(base)); err == nil {
		t.Fatal("port 70000 should fail")
	}
}
