package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/courseproject/frontend"
	"example.com/courseproject/internal/demo"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/runtimeapp"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Демо:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("demo", flag.ContinueOnError)
	scenario := flags.String("case", "repeat", "happy, repeat, forged, modified или expired")
	web := flags.Bool("web", false, "запустить локальный интерфейс")
	step := flags.Bool("step", false, "ждать Enter перед каждым шагом")
	if err := flags.Parse(args); err != nil {
		return err
	}
	values, err := demo.Load()
	if err != nil {
		return err
	}
	client, err := demo.LocalClient(values)
	if err != nil {
		return err
	}
	if *web {
		return serve(client, values)
	}
	cases := []string{*scenario}
	if *scenario == "rejections" {
		cases = []string{"forged", "modified", "expired"}
	}
	input := bufio.NewReader(os.Stdin)
	for _, id := range cases {
		plan, ok := demo.Plan(id)
		if !ok {
			return fmt.Errorf("неизвестный сценарий %s", id)
		}
		fmt.Printf("\n=== %s ===\n", plan.Title)
		var state demo.State
		err = client.Run(context.Background(), id, &state, func(action string) error {
			if !*step {
				return nil
			}
			fmt.Printf("Enter — %s ", action)
			_, err := input.ReadString('\n')
			return err
		}, show)
		if err != nil {
			return err
		}
		fmt.Printf("PASS %s · заказ %s · результат %s\n", id, state.OrderStatus, state.Delivery)
	}
	return nil
}

func show(trace demo.Trace) {
	fmt.Printf("\n> %s → %s %s\n", trace.Service, trace.Method, trace.Path)
	if trace.Request != nil {
		fmt.Println(string(trace.Request))
	}
	if trace.Reason != "" {
		fmt.Println(trace.Reason)
	}
	if trace.Status == 0 {
		return
	}
	fmt.Printf("< HTTP %d · X-Request-ID %s\n", trace.Status, trace.RequestID)
	var out bytes.Buffer
	if json.Indent(&out, trace.Response, "", "  ") == nil {
		fmt.Println(out.String())
	}
	if trace.Exchange != nil {
		detail, err := json.MarshalIndent(trace.Exchange, "", "  ")
		if err == nil {
			fmt.Printf("Обмен между сервисами:\n%s\n", detail)
		}
	}
	if trace.Sender != nil {
		detail, err := json.MarshalIndent(trace.Sender, "", "  ")
		if err == nil {
			fmt.Printf("Данные, покрытые HMAC:\n%s\n", detail)
		}
	}
	if trace.DetailUnavailable {
		fmt.Println("Сервис не вернул детали этой попытки.")
	}

}

func serve(client *demo.Client, values map[string]string) error {
	port, err := demo.Port(values, "DEMO_PORT", 8090)
	if err != nil {
		return err
	}
	var model demo.Model
	if values["YANDEX_API_KEY"] != "" && values["YANDEX_FOLDER_ID"] != "" {
		model = demo.NewAlice(values["YANDEX_API_KEY"], values["YANDEX_FOLDER_ID"], httpx.Client(30*time.Second))
	}
	secrets := []string{values["YANDEX_API_KEY"], values["SHOP_ORDERS_TOKEN"], values["SHOP_AUDIT_TOKEN"], values["PROVIDER_OPERATOR_TOKEN"], values["WEBHOOK_HMAC_KEY_HEX"],
		values["PROVIDER_REGISTRATION_TOKEN"], values["SHOP_DB_PASSWORD"], values["PROVIDER_DB_PASSWORD"], values["POSTGRES_PASSWORD"]}
	analyzer := &demo.Analyzer{Read: client.Rejections, Model: model, History: ".demo/analysis.jsonl", Secrets: secrets}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	fmt.Fprintln(os.Stderr, "Webhook Lab: http://"+addr)
	return runtimeapp.Serve(ctx, addr, demo.Web(client, analyzer, frontend.Pages), slog.New(slog.NewJSONHandler(os.Stderr, nil)))
}
