package config

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"time"
)

type Config struct {
	Addr, DatabaseURL, PeerURL, OperatorToken, SecondaryToken, RegistrationToken string
	Key                                                                          []byte
	Timeout                                                                      time.Duration
	LogLevel                                                                     slog.Level
}

func Load(role string, getenv func(string) string) (Config, error) {
	names := map[string]struct{ prefix, peer, operator, secondary string }{
		"shop":     {"SHOP", "PROVIDER_BASE_URL", "SHOP_ORDERS_TOKEN", "SHOP_AUDIT_TOKEN"},
		"provider": {"PROVIDER", "SHOP_WEBHOOK_URL", "PROVIDER_OPERATOR_TOKEN", "PROVIDER_REGISTRATION_TOKEN"},
	}
	selected, ok := names[role]
	if !ok {
		return Config{}, fmt.Errorf("unknown service role")
	}
	fields := []string{selected.prefix + "_HTTP_ADDR", selected.prefix + "_DB_NAME",
		selected.prefix + "_DB_USER", selected.prefix + "_DB_PASSWORD", "POSTGRES_HOST", "POSTGRES_PORT",
		"WEBHOOK_HMAC_KEY_HEX", selected.peer, selected.operator, selected.secondary,
		"PROVIDER_REGISTRATION_TOKEN", "OUTBOUND_HTTP_TIMEOUT", "LOG_LEVEL"}
	for _, name := range fields {
		if getenv(name) == "" {
			return Config{}, fmt.Errorf("missing %s", name)
		}
	}
	key, err := hex.DecodeString(getenv("WEBHOOK_HMAC_KEY_HEX"))
	if err != nil || len(key) != 32 {
		return Config{}, fmt.Errorf("WEBHOOK_HMAC_KEY_HEX must encode 32 bytes")
	}
	peer, err := url.Parse(getenv(selected.peer))
	if err != nil || peer.Hostname() == "" || (peer.Scheme != "http" && peer.Scheme != "https") ||
		peer.User != nil || peer.RawQuery != "" || peer.Fragment != "" {
		return Config{}, fmt.Errorf("invalid %s", selected.peer)
	}
	timeout, err := time.ParseDuration(getenv("OUTBOUND_HTTP_TIMEOUT"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("invalid OUTBOUND_HTTP_TIMEOUT")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(getenv("LOG_LEVEL"))); err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL")
	}
	port, err := strconv.ParseUint(getenv("POSTGRES_PORT"), 10, 16)
	if err != nil || port == 0 {
		return Config{}, fmt.Errorf("invalid POSTGRES_PORT")
	}
	operator, secondary := getenv(selected.operator), getenv(selected.secondary)
	if operator == secondary {
		return Config{}, fmt.Errorf("operator and secondary tokens must differ")
	}
	mode := getenv("POSTGRES_SSLMODE")
	query := url.Values{}
	switch mode {
	case "", "disable":
		mode = "disable"
	case "verify-full":
		ca := getenv("POSTGRES_SSLROOTCERT")
		if ca == "" {
			return Config{}, fmt.Errorf("missing POSTGRES_SSLROOTCERT")
		}
		query.Set("sslrootcert", ca)
	default:
		return Config{}, fmt.Errorf("invalid POSTGRES_SSLMODE")
	}
	query.Set("sslmode", mode)
	db := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(getenv(selected.prefix+"_DB_USER"), getenv(selected.prefix+"_DB_PASSWORD")),
		Host:     net.JoinHostPort(getenv("POSTGRES_HOST"), strconv.FormatUint(port, 10)),
		Path:     "/" + getenv(selected.prefix+"_DB_NAME"),
		RawQuery: query.Encode(),
	}
	return Config{Addr: getenv(selected.prefix + "_HTTP_ADDR"), DatabaseURL: db.String(), PeerURL: peer.String(),
		OperatorToken: operator, SecondaryToken: secondary, RegistrationToken: getenv("PROVIDER_REGISTRATION_TOKEN"),
		Key: key, Timeout: timeout, LogLevel: level}, nil
}
