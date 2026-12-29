package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	ossignal "os/signal"
	"strings"
	"syscall"
	"time"

	"Knit/internal/signal"
)

func main() {
	port := envOr("PORT", "8080")
	addr := ":" + port

	var origins []string
	if raw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); raw != "" {
		for _, o := range strings.Split(raw, ",") {
			if o = strings.TrimSpace(o); o != "" {
				origins = append(origins, o)
			}
		}
	}

	roomTTL := signal.DefaultRoomTTL
	if raw := strings.TrimSpace(os.Getenv("ROOM_TTL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			roomTTL = d
		}
	}

	enableRelay := !strings.EqualFold(os.Getenv("ENABLE_RELAY"), "false")

	var iceServers []signal.ICEServer
	iceServers = append(iceServers, signal.ICEServer{
		URLs: []string{
			"stun:stun.l.google.com:19302",
			"stun:stun1.l.google.com:19302",
			"stun:stun.cloudflare.com:3478",
		},
	})
	if rawTURN := strings.TrimSpace(os.Getenv("TURN_URLS")); rawTURN != "" {
		var urls []string
		for _, u := range strings.Split(rawTURN, ",") {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
		if len(urls) > 0 {
			iceServers = append(iceServers, signal.ICEServer{
				URLs:       urls,
				Username:   os.Getenv("TURN_USERNAME"),
				Credential: os.Getenv("TURN_CREDENTIAL"),
			})
		}
	}

	sig := signal.NewServer(signal.Config{
		AllowedOrigins: origins,
		RoomTTL:        roomTTL,
		EnableRelay:    enableRelay,
		ICEServers:     iceServers,
	})
	defer sig.Close()

	srv := &http.Server{
		Addr:              addr,
		Handler:           sig.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := ossignal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("Knit signaling server listening on %s (relay=%v, ttl=%s)", addr, enableRelay, roomTTL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	fmt.Println()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
