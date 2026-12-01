package config

import "testing"

func TestLoad(t *testing.T) {
	settings := map[string]string{
		"KAFKA_BROKERS":        "kafka-a.test:12345, kafka-b.test:12345,",
		"AUDIT_KAFKA_USERNAME": "keysy-audit",
		"AUDIT_KAFKA_PASSWORD": "secret",
		"KAFKA_CA_FILE":        "/etc/keysy/aiven-ca.pem",
		"AUDIT_DATABASE_URL":   "postgres://localhost/audit",
		"AUDIT_INTERNAL_KEY":   "internal-key",
	}
	for name, value := range settings {
		t.Setenv(name, value)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.KafkaBrokers) != 2 || c.KafkaBrokers[1] != "kafka-b.test:12345" || c.KafkaUsername != "keysy-audit" || c.KafkaPassword != "secret" || c.KafkaCAFile != "/etc/keysy/aiven-ca.pem" || c.DatabaseURL != "postgres://localhost/audit" || c.InternalKey != "internal-key" {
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
