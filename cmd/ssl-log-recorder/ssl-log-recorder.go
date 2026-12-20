package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
)

var addressVisionLegacy = flag.String("vision-legacy-address", "224.5.23.2:10005", "Multicast address for vision 2010 (legacy)")
var addressVision = flag.String("vision-address", "224.5.23.2:10006", "Multicast address for vision 2014")
var addressVisionTracker = flag.String("vision-tracker-address", "224.5.23.2:10010", "Multicast address for vision tracker 2020")
var addressReferee = flag.String("referee-address", "224.5.23.1:10003", "Multicast address for referee 2013")
var visionLegacyEnabled = flag.Bool("vision-legacy-enabled", true, "Record legacy vision packages")
var visionEnabled = flag.Bool("vision-enabled", true, "Record vision packages")
var visionTrackerEnabled = flag.Bool("vision-tracker-enabled", true, "Record vision tracker packages")
var refereeEnabled = flag.Bool("referee-enabled", true, "Record referee packages")

var feedbackEnabled = flag.Bool("feedback-enabled", true, "Record CM4 feedback (overrides SSL_LOG_RECORDER_FEEDBACK_ENABLED)")
var feedbackConfigPath = flag.String("feedback-config", "", "JSON settings for the CM4 raw feedback feeds")
var feedbackAddr = flag.String("feedback-address", "", "Optional raw UDP input (single-source form)")
var extraFeedback []string

func init() {
	flag.Func("feedback-input", "Repeatable raw UDP input: source-id=address:port", func(value string) error {
		extraFeedback = append(extraFeedback, value)
		return nil
	})
}

var feedbackID = flag.String("feedback-source", "cm4", "Identifier for -feedback-address")
var feedbackFormat = flag.String("feedback-format", "cm4.raw", "cm4.raw or unknown")
var feedbackVersion = flag.String("feedback-version", "", "Known raw wire format major.minor; omit if unknown")
var interfaceName = flag.String("interface", "", "Optional multicast network interface")
var outputDir = flag.String("output-dir", ".", "Existing directory for the match recording")

func main() {
	flag.Parse()
	if flag.NArg() > 0 {
		log.Fatal("Unexpected arguments: ", flag.Args())
	}
	var inputs []*input
	add := func(enabled bool, name, addr string, kind persistence.MessageId) {
		if enabled {
			inputs = append(inputs, &input{name: name, address: addr, kind: kind})
		}
	}
	add(*visionLegacyEnabled, "vision-legacy", *addressVisionLegacy, persistence.MessageSslVision2010)
	add(*visionEnabled, "vision", *addressVision, persistence.MessageSslVision2014)
	add(*visionTrackerEnabled, "vision-tracker", *addressVisionTracker, persistence.MessageSslVisionTracker2020)
	add(*refereeEnabled, "referee", *addressReferee, persistence.MessageSslRefbox2013)
	var manual, explicitEnabled bool
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "feedback-enabled":
			explicitEnabled = true
		case "feedback-address", "feedback-source", "feedback-input", "feedback-format", "feedback-version":
			manual = true
		}
	})
	raw, err := selectFeedbackInputs(*feedbackEnabled, explicitEnabled, os.Getenv("SSL_LOG_RECORDER_FEEDBACK_ENABLED"), *feedbackConfigPath, manual)
	if err != nil {
		log.Fatal(err)
	}
	inputs = append(inputs, raw...)
	var iface *net.Interface
	if *interfaceName != "" {
		iface, err = net.InterfaceByName(*interfaceName)
		if err != nil {
			log.Fatal(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := record(ctx, *outputDir, inputs, iface); err != nil {
		log.Fatal(err)
	}
}

func record(ctx context.Context, dir string, inputs []*input, iface *net.Interface) error {
	feedback, err := validateInputs(inputs)
	if err != nil {
		return err
	}
	// Feedback is explicitly requested; do not silently claim it started if
	// its receive socket cannot be opened.
	for _, in := range inputs {
		if in.feedback != nil && !in.implicit {
			if err := in.open(iface); err != nil {
				return fmt.Errorf("listen %s: %w", in.name, err)
			}
			defer in.conn.Close()
		}
	}
	r, err := reserve(dir, time.Now(), feedback)
	if err != nil {
		return err
	}
	log.Printf("Recording %s", r.stem)
	return capture(ctx, r, inputs, iface)
}

func capture(ctx context.Context, r *recording, inputs []*input, iface *net.Interface) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var officialMu, feedbackMu sync.Mutex
	var wg sync.WaitGroup
	type failure struct {
		in  *input
		err error
	}
	failures := make(chan failure, len(inputs))
	for _, in := range inputs {
		wg.Add(1)
		go func(in *input) {
			defer wg.Done()
			err := in.run(ctx, iface, func(stamp int64, b []byte) error {
				if in.feedback != nil {
					feedbackMu.Lock()
					defer feedbackMu.Unlock()
					return in.feedback.write(r.feedback, stamp, b)
				}
				officialMu.Lock()
				defer officialMu.Unlock()
				return r.official.Write(&persistence.Message{Timestamp: stamp, MessageType: persistence.MessageType{Id: in.kind}, Message: b})
			})
			if err != nil {
				failures <- failure{in, fmt.Errorf("%s: %w", in.name, err)}
			}
		}(in)
	}
	var officialErr, feedbackErr error
	note := func(f failure) {
		if f.in.feedback != nil {
			feedbackErr = errors.Join(feedbackErr, f.err)
			log.Printf("Feedback input failed; official recording continues: %v", f.err)
		} else {
			officialErr = errors.Join(officialErr, f.err)
		}
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case f := <-failures:
			note(f)
			if f.in.feedback == nil {
				break loop
			}
		case <-tick.C:
			fmt.Print("\r")
			for _, in := range inputs {
				fmt.Printf(" | %s: %7d", in.name, in.received.Load())
			}
			fmt.Print(" |")
		}
	}
	stop()
	wg.Wait()
	close(failures)
	for f := range failures {
		note(f)
	}
	return r.finish(officialErr, feedbackErr)
}
