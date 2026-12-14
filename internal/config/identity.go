package config

import (
	"fmt"
	"os"
	"strings"
)

type IdentityConfig struct{ ProjectID, ProjectNumber, Environment, AppCheckMode string }

func LoadIdentity() IdentityConfig {
	return IdentityConfig{ProjectID: os.Getenv("FIREBASE_PROJECT_ID"), ProjectNumber: os.Getenv("FIREBASE_PROJECT_NUMBER"), Environment: getString("ENVIRONMENT", "local"), AppCheckMode: getString("FIREBASE_APP_CHECK_MODE", "off")}
}
func (c IdentityConfig) Validate() error {
	switch c.Environment {
	case "local", "development", "test", "staging", "production":
	default:
		return fmt.Errorf("invalid identity ENVIRONMENT")
	}
	if c.ProjectID == "" || strings.TrimSpace(c.ProjectID) != c.ProjectID || strings.ContainsAny(c.ProjectID, "/ :\t\r\n") {
		return fmt.Errorf("explicit FIREBASE_PROJECT_ID is required")
	}
	switch c.AppCheckMode {
	case "off", "observe", "enforce":
	default:
		return fmt.Errorf("FIREBASE_APP_CHECK_MODE must be off, observe or enforce")
	}
	if c.AppCheckMode != "off" {
		if len(c.ProjectNumber) < 6 || len(c.ProjectNumber) > 20 || strings.IndexFunc(c.ProjectNumber, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return fmt.Errorf("App Check requires numeric FIREBASE_PROJECT_NUMBER from the trusted project")
		}
	}
	emulator := os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != ""
	if emulator && ((c.Environment != "local" && c.Environment != "test") || !strings.HasPrefix(c.ProjectID, "demo-")) {
		return fmt.Errorf("Firebase emulator requires local/test environment and isolated demo- project")
	}
	if c.Environment == "production" {
		if os.Getenv("DRIVER_WS_JWT_SECRET") != "" || os.Getenv("FIREBASE_AUTH_MODE") != "" {
			return fmt.Errorf("production rejects legacy/test authentication configuration")
		}
		if c.AppCheckMode != "enforce" {
			return fmt.Errorf("production requires App Check enforcement and integrated mobile clients")
		}
	}
	return nil
}
