package config

import "testing"

func TestLoad(t *testing.T) {
	settings := map[string]string{
		"NOTIFY_DATABASE_URL": "postgres://keysy_notify:secret@localhost:5432/postgres",
		"RESEND_API_KEY":      "re_test",
	}
	for name, value := range settings {
		t.Setenv(name, value)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != settings["NOTIFY_DATABASE_URL"] || c.ResendAPIKey != "re_test" {
		t.Fatalf("unexpected config: %+v", c)
	}
	for name := range settings {
		t.Run("missing "+name, func(t *testing.T) {
			t.Setenv(name, " ")
			if _, err := Load(); err == nil {
				t.Fatalf("accepted a blank %s", name)
			}
		})
	}
}
