// Command feed is the runnable market-data feed example: it connects
// to the public Binance WebSocket streams, subscribes to BTCUSDT
// trades and top-20 depth, and prints the events until interrupted.
//
// Needs network. Run it by hand; it is not run by CI:
//
//	go run ./examples/feed
//
// Public streams only: no API keys, no auth, no order placement.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/alibaqbani/tradewind/feed"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := feed.NewClient(feed.Config{})
	if err := client.Connect(ctx); err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	if err := client.SubscribeTrade(ctx, "BTCUSDT"); err != nil {
		log.Fatalf("subscribe trade: %v", err)
	}
	if err := client.SubscribeDepth(ctx, "BTCUSDT", 20); err != nil {
		log.Fatalf("subscribe depth: %v", err)
	}
	fmt.Println("streaming BTCUSDT trades and depth; Ctrl-C to stop")

	for ev := range client.Events() {
		switch ev.Kind {
		case feed.KindTrade:
			fmt.Printf("trade %s %.2f x %.4f (%s)\n",
				ev.Trade.Symbol, ev.Trade.Price, ev.Trade.Quantity, ev.Trade.Side)
		case feed.KindDepth:
			bid, ask := ev.Depth.BestBidAsk()
			fmt.Printf("depth %s bid %.2f ask %.2f spread %.2f\n",
				ev.Depth.Symbol, bid, ask, ev.Depth.Spread())
		}
	}
	fmt.Printf("stopped, %d events dropped\n", client.Dropped())
}
