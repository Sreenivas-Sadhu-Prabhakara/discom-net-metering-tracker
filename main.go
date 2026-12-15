// Command discom-net-metering-tracker follows rooftop solar net-metering
// applications through a distribution licensee's stages, and keeps an
// append-only record of what happened and when, so that the one question that
// decides whether a delay is anybody's fault can be answered: on the day the
// timeline was missed, whose court was the application in?
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: there is no telemetry, no update check, no link to
// any DISCOM portal and no hosted status page.
//
// It ships with no DISCOM profile. There are dozens of distribution licensees
// in India, each with its own forms, fees, inspection stages and timelines,
// and those timelines are set by state commission regulations that are
// amended. A seeded profile would be wrong for almost everybody and believed
// anyway, so the stages, documents, fees and SLA days are the installer's to
// enter from their own licensee's published procedure, and every figure is
// shown as unconfirmed until the installer says they have checked it.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:20332", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./discom-net-metering-tracker-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("discom-net-metering-tracker: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("DISCOM net-metering tracker")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
