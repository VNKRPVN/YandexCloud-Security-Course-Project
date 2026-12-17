package demo

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"example.com/courseproject/internal/httpx"
)

func Load() (map[string]string, error) {
	values := map[string]string{}
	file, err := os.Open(".env")
	if err == nil {
		defer func() { _ = file.Close() }()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			name, value, ok := strings.Cut(line, "=")
			if !ok {
				return nil, errors.New("некорректная строка в .env")
			}
			values[strings.TrimSpace(name)] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
		if err := scanner.Err(); err != nil {
			return nil, errors.New("не удалось прочитать .env")
		}
	} else if !os.IsNotExist(err) {
		return nil, errors.New("не удалось открыть .env")
	}
	for _, name := range []string{"SHOP_ORDERS_TOKEN", "SHOP_AUDIT_TOKEN", "PROVIDER_OPERATOR_TOKEN", "WEBHOOK_HMAC_KEY_HEX",
		"SHOP_HOST", "PROVIDER_HOST", "SHOP_HOST_PORT", "PROVIDER_HOST_PORT", "YANDEX_FOLDER_ID", "YANDEX_API_KEY", "DEMO_PORT", "DEMO_TRACE_ENABLED", "DEMO_SHOW_ORDER_KEY"} {
		if value, ok := os.LookupEnv(name); ok {
			values[name] = value
		}
	}
	return values, nil
}

func DecodeKey(value string) ([]byte, error) {
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, errors.New("проверьте WEBHOOK_HMAC_KEY_HEX локального стенда")
	}
	return key, nil
}

func Port(values map[string]string, name string, fallback int) (int, error) {
	raw := values[name]
	if raw == "" {
		return fallback, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("некорректный порт %s", name)
	}
	return port, nil
}

func LocalClient(values map[string]string) (*Client, error) {
	shop, err := serviceURL(values, "SHOP", 8080)
	if err != nil {
		return nil, err
	}
	provider, err := serviceURL(values, "PROVIDER", 8081)
	if err != nil {
		return nil, err
	}
	client := httpx.Client(8 * time.Second)
	client.Transport = &http.Transport{Proxy: nil}
	demo := New(shop, provider, values, client)
	if option := values["DEMO_SHOW_ORDER_KEY"]; option != "" {
		demo.showOrderKey = option == "1"
	} else {
		demo.showOrderKey = localHost(strings.TrimPrefix(shop, "http://")) &&
			localHost(strings.TrimPrefix(provider, "http://"))
	}
	return demo, nil
}

func serviceURL(values map[string]string, name string, fallback int) (string, error) {
	port, err := Port(values, name+"_HOST_PORT", fallback)
	if err != nil {
		return "", err
	}
	host := values[name+"_HOST"]
	if host == "" {
		host = "127.0.0.1"
	}
	if host != "localhost" && net.ParseIP(host) == nil {
		return "", fmt.Errorf("%s_HOST должен содержать IP-адрес или localhost", name)
	}
	endpoint := url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port))}
	return endpoint.String(), nil
}
