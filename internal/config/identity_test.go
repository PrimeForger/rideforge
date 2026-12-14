package config

import "testing"

func TestProductionRejectsInsecureIdentityConfiguration(t *testing.T) {
	t.Setenv("DRIVER_WS_JWT_SECRET", "")
	t.Setenv("FIREBASE_AUTH_MODE", "")
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "")
	valid := IdentityConfig{ProjectID: "staging-fixture", ProjectNumber: "1234567890", Environment: "production", AppCheckMode: "enforce"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"FIREBASE_AUTH_EMULATOR_HOST", "DRIVER_WS_JWT_SECRET", "FIREBASE_AUTH_MODE"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "unsafe")
			if valid.Validate() == nil {
				t.Fatal("production accepted insecure configuration")
			}
		})
	}
	valid.AppCheckMode = "off"
	if valid.Validate() == nil {
		t.Fatal("production accepted missing mobile abuse gate")
	}
}

func TestAppCheckRequiresTrustedNumericProject(t *testing.T) {
	for _, number := range []string{"", "rideforge-project", "123 456", "-123456"} {
		if (IdentityConfig{ProjectID: "staging-project", ProjectNumber: number, Environment: "staging", AppCheckMode: "enforce"}).Validate() == nil {
			t.Fatal("invalid App Check numeric project accepted")
		}
	}
}

func TestProductionWorkerRejectsEmulatorWithoutRequiringFirebase(t *testing.T) {
	t.Setenv("RIDEFORGE_ROLE", "worker")
	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("FIREBASE_PROJECT_ID", "")
	t.Setenv("DRIVER_WS_JWT_SECRET", "")
	t.Setenv("FIREBASE_AUTH_MODE", "")
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "")
	if err := Load().ValidateRuntime(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", "localhost:9099")
	if Load().ValidateRuntime() == nil {
		t.Fatal("production worker accepted emulator configuration")
	}
}
