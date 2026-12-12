package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port, DatabaseURL, SupabaseURL, WebAppURL, AuditURL, KMSURL string
	AuditInternalKey, KMSInternalKey                            string
	CookieKey                                                   []byte
	LocalHTTP                                                   bool
	// Kafka is empty until KAFKA_BROKERS is set; then api runs the outbox relay.
	Kafka Kafka
}

type Kafka struct {
	Brokers                    []string
	Username, Password, CAFile string
}

func Load() (Config, error) {
	c := Config{Port: os.Getenv("PORT"), DatabaseURL: os.Getenv("DATABASE_URL"), SupabaseURL: os.Getenv("SUPABASE_URL"), WebAppURL: os.Getenv("WEB_APP_URL"), AuditURL: os.Getenv("AUDIT_URL"), AuditInternalKey: os.Getenv("AUDIT_INTERNAL_KEY"), KMSURL: os.Getenv("KMS_URL"), KMSInternalKey: os.Getenv("KMS_INTERNAL_KEY")}
	for name, value := range map[string]string{"DATABASE_URL": c.DatabaseURL, "SUPABASE_URL": c.SupabaseURL, "WEB_APP_URL": c.WebAppURL, "AUDIT_URL": c.AuditURL, "AUDIT_INTERNAL_KEY": c.AuditInternalKey, "KMS_URL": c.KMSURL, "KMS_INTERNAL_KEY": c.KMSInternalKey} {
		if strings.TrimSpace(value) == "" {
			return c, fmt.Errorf("%s is required", name)
		}
	}
	for name, value := range map[string]*string{"AUDIT_URL": &c.AuditURL, "KMS_URL": &c.KMSURL} {
		u, err := url.Parse(*value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return c, fmt.Errorf("%s must be an http or https URL without credentials, query, or fragment", name)
		}
		*value = strings.TrimSuffix(*value, "/")
	}
	database, err := url.Parse(c.DatabaseURL)
	if err != nil || (database.Scheme != "postgres" && database.Scheme != "postgresql") || database.Hostname() == "" {
		return c, fmt.Errorf("DATABASE_URL must be a PostgreSQL URL")
	}
	for name, value := range map[string]string{"SUPABASE_URL": c.SupabaseURL, "WEB_APP_URL": c.WebAppURL} {
		u, err := url.Parse(value)
		if err != nil {
			return c, fmt.Errorf("%s must be a valid URL", name)
		}
		local := name == "WEB_APP_URL" && u.Scheme == "http" && u.Hostname() == "localhost"
		if (u.Scheme != "https" && !local) || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (name == "SUPABASE_URL" && u.Path != "" && u.Path != "/") {
			return c, fmt.Errorf("%s requires HTTPS except localhost browser URLs; credentials, query, and fragment are forbidden", name)
		}
		if name == "WEB_APP_URL" {
			c.LocalHTTP = local
		}
	}
	if c.Port == "" {
		c.Port = "8081"
	}
	port, err := strconv.Atoi(c.Port)
	if err != nil || port < 1 || port > 65535 {
		return c, fmt.Errorf("PORT must be between 1 and 65535")
	}
	c.CookieKey, err = base64.StdEncoding.DecodeString(os.Getenv("OAUTH_COOKIE_KEY"))
	if err != nil || len(c.CookieKey) != 32 {
		return c, fmt.Errorf("OAUTH_COOKIE_KEY must be a base64-encoded 32-byte key")
	}
	c.SupabaseURL = strings.TrimRight(c.SupabaseURL, "/")
	c.Kafka, err = loadKafka()
	return c, err
}

func loadKafka() (Kafka, error) {
	brokers := strings.TrimSpace(os.Getenv("KAFKA_BROKERS"))
	if brokers == "" {
		return Kafka{}, nil
	}
	k := Kafka{Username: os.Getenv("KAFKA_USERNAME"), Password: os.Getenv("KAFKA_PASSWORD"), CAFile: os.Getenv("KAFKA_CA_FILE")}
	for _, address := range strings.Split(brokers, ",") {
		if address = strings.TrimSpace(address); address != "" {
			k.Brokers = append(k.Brokers, address)
		}
	}
	if k.Brokers == nil {
		return k, fmt.Errorf("KAFKA_BROKERS contains no address")
	}
	if k.Username == "" || k.Password == "" || k.CAFile == "" {
		return k, fmt.Errorf("KAFKA_USERNAME, KAFKA_PASSWORD, and KAFKA_CA_FILE are required when KAFKA_BROKERS is set")
	}
	return k, nil
}
