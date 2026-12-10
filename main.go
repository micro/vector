package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/micro/vector/internal/desk"
	"github.com/micro/vector/internal/ride"
	"github.com/micro/vector/internal/ride/uber"
	"github.com/micro/vector/internal/services"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	address := flag.String("address", "127.0.0.1:8080", "loopback HTTP address")
	path := flag.String("data", "data/vector.db", "SQLite database path")
	rides := flag.String("rides", "", "ride provider (uber); defaults to disconnected")
	flag.Parse()
	host, _, err := net.SplitHostPort(*address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("use a loopback address: this demo has no user authentication")
	}
	db, err := services.Open(*path)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = services.Seed(db); err != nil {
		return err
	}
	var provider ride.Provider
	if *rides != "" {
		if *rides != "uber" {
			return fmt.Errorf("supported ride provider: uber")
		}
		provider, err = uber.FromEnv()
		if err != nil {
			return err
		}
	}
	token := rand.Text()
	runtime, err := services.Start(db, services.Approval{Token: token}, provider)
	if err != nil {
		return err
	}
	defer runtime.Close()
	listener, err := net.Listen("tcp", *address)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: desk.New(runtime.Client, token, provider), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	fmt.Printf("Vector Mobility: http://%s\nLocal operator · booking requires provider setup · operations scenarios are simulated\n", listener.Addr())
	select {
	case err = <-done:
		if err != http.ErrServerClosed {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
