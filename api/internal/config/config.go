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
	Port, DatabaseURL, SupabaseURL, WebAppURL, KMSURL string
	KMSInternalKey                                    string
	CookieKey                                         []byte
	LocalHTTP                                         bool
}

func Load() (Config, error) {
	c := Config{Port: os.Getenv("PORT"), DatabaseURL: os.Getenv("DATABASE_URL"), SupabaseURL: os.Getenv("SUPABASE_URL"), WebAppURL: os.Getenv("WEB_APP_URL"), KMSURL: os.Getenv("KMS_URL"), KMSInternalKey: os.Getenv("KMS_INTERNAL_KEY")}
	for name, value := range map[string]string{"DATABASE_URL": c.DatabaseURL, "SUPABASE_URL": c.SupabaseURL, "WEB_APP_URL": c.WebAppURL, "KMS_URL": c.KMSURL, "KMS_INTERNAL_KEY": c.KMSInternalKey} {
		if strings.TrimSpace(value) == "" {
			return c, fmt.Errorf("%s is required", name)
		}
	}
	kmsURL, err := url.Parse(c.KMSURL)
	if err != nil || (kmsURL.Scheme != "http" && kmsURL.Scheme != "https") || kmsURL.Hostname() == "" || kmsURL.User != nil || kmsURL.RawQuery != "" || kmsURL.ForceQuery || kmsURL.Fragment != "" || (kmsURL.Path != "" && kmsURL.Path != "/") {
		return c, fmt.Errorf("KMS_URL must be an http or https URL without credentials, query, or fragment")
	}
	c.KMSURL = strings.TrimSuffix(c.KMSURL, "/")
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
	return c, nil
}
