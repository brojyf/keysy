package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func environment(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{"PORT": "", "DATABASE_URL": "postgres://user:password@localhost:5432/keysy", "SUPABASE_URL": "https://project.supabase.co/", "WEB_APP_URL": "https://dashboard.keysy.net/", "AUDIT_URL": "http://localhost:8082", "AUDIT_INTERNAL_KEY": "internal-key", "KMS_URL": "http://localhost:8083", "KMS_INTERNAL_KEY": "kms-key", "OAUTH_COOKIE_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))} {
		t.Setenv(name, value)
	}
}

func TestConfig(t *testing.T) {
	environment(t)
	c, err := Load()
	if err != nil || c.Port != "8081" || c.LocalHTTP || c.SupabaseURL != "https://project.supabase.co" || len(c.CookieKey) != 32 || c.AuditInternalKey != "internal-key" || c.KMSURL != "http://localhost:8083" || c.KMSInternalKey != "kms-key" {
		t.Fatalf("unexpected config: %v", err)
	}
	t.Setenv("WEB_APP_URL", "http://localhost:5173/")
	c, err = Load()
	if err != nil || !c.LocalHTTP {
		t.Fatal("local config rejected")
	}
	for _, item := range []struct{ name, value string }{
		{"DATABASE_URL", ""}, {"DATABASE_URL", "https://localhost/db"}, {"DATABASE_URL", "postgres:///db"},
		{"SUPABASE_URL", "http://localhost"}, {"SUPABASE_URL", "https://project.test/path"}, {"SUPABASE_URL", "https://project.test/?key=x"},
		{"AUDIT_INTERNAL_KEY", ""}, {"KMS_INTERNAL_KEY", ""}, {"WEB_APP_URL", ""}, {"WEB_APP_URL", "http://localhost.evil.test"}, {"WEB_APP_URL", "//dashboard.test"}, {"WEB_APP_URL", "https://user:password@dashboard.test"}, {"WEB_APP_URL", "https://dashboard.test/#x"},
		{"PORT", "0"}, {"PORT", "65536"}, {"PORT", "bad"}, {"OAUTH_COOKIE_KEY", "invalid"}, {"OAUTH_COOKIE_KEY", base64.StdEncoding.EncodeToString([]byte("short"))},
	} {
		t.Run(item.name+item.value, func(t *testing.T) {
			environment(t)
			t.Setenv(item.name, item.value)
			if _, err := Load(); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
}

func TestKafkaConfig(t *testing.T) {
	environment(t)
	for _, name := range []string{"KAFKA_BROKERS", "KAFKA_USERNAME", "KAFKA_PASSWORD", "KAFKA_CA_FILE"} {
		t.Setenv(name, "")
	}
	c, err := Load()
	if err != nil || c.Kafka.Brokers != nil {
		t.Fatalf("relay enabled without KAFKA_BROKERS: %v", err)
	}
	t.Setenv("KAFKA_BROKERS", "kafka-a.test:12345,kafka-b.test:12345")
	if _, err := Load(); err == nil {
		t.Fatal("accepted KAFKA_BROKERS without credentials")
	}
	t.Setenv("KAFKA_USERNAME", "relay")
	t.Setenv("KAFKA_PASSWORD", "secret")
	if _, err := Load(); err == nil {
		t.Fatal("accepted KAFKA_BROKERS without KAFKA_CA_FILE")
	}
	t.Setenv("KAFKA_CA_FILE", "/etc/keysy/aiven-ca.pem")
	c, err = Load()
	if err != nil || len(c.Kafka.Brokers) != 2 || c.Kafka.Brokers[1] != "kafka-b.test:12345" || c.Kafka.Username != "relay" || c.Kafka.CAFile != "/etc/keysy/aiven-ca.pem" {
		t.Fatalf("unexpected Kafka config: %+v %v", c.Kafka, err)
	}
	t.Setenv("KAFKA_BROKERS", "kafka-a.test:12345, kafka-b.test:12345,")
	c, err = Load()
	if err != nil || len(c.Kafka.Brokers) != 2 || c.Kafka.Brokers[1] != "kafka-b.test:12345" {
		t.Fatalf("brokers not trimmed: %q %v", c.Kafka.Brokers, err)
	}
	t.Setenv("KAFKA_BROKERS", " , ")
	if _, err := Load(); err == nil {
		t.Fatal("accepted KAFKA_BROKERS without an address")
	}
}

func TestServiceURLs(t *testing.T) {
	for _, name := range []string{"AUDIT_URL", "KMS_URL"} {
		for _, tc := range []struct {
			value, want string
			valid       bool
		}{
			{"", name + " is required", false}, {"ftp://host", "", false}, {"http://user:pass@host", "", false},
			{"http://host/?x=1", "", false}, {"http://host/#fragment", "", false}, {"http://host/path", "", false},
			{"http://host/", "http://host", true}, {"https://host", "https://host", true},
		} {
			t.Run(name+tc.value, func(t *testing.T) {
				environment(t)
				t.Setenv(name, tc.value)
				c, err := Load()
				if tc.valid {
					if got := map[string]string{"AUDIT_URL": c.AuditURL, "KMS_URL": c.KMSURL}[name]; err != nil || got != tc.want {
						t.Fatalf("config=%+v err=%v", c, err)
					}
				} else if err == nil || (tc.want != "" && err.Error() != tc.want) {
					t.Fatalf("err=%v", err)
				}
			})
		}
	}
}
