package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip11"
)

// result holds the measured characteristics of a single relay.
type result struct {
	URL      string
	Network  string // clearnet, tor, i2p, loki
	RTTOpen  time.Duration
	RTTRead  time.Duration
	ReadOK   bool
	Info     *nip11.RelayInformationDocument
	Err      error
}

// networkOf classifies a relay URL by its host suffix.
func networkOf(url string) string {
	host := url
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	if i := strings.IndexAny(host, "/:"); i >= 0 {
		host = host[:i]
	}
	switch {
	case strings.HasSuffix(host, ".onion"):
		return "tor"
	case strings.HasSuffix(host, ".i2p"):
		return "i2p"
	case strings.HasSuffix(host, ".loki"):
		return "loki"
	default:
		return "clearnet"
	}
}

// infoAttempts is how many times the NIP-11 document is requested.
const infoAttempts = 3

// infoRetryDelay is the wait before the second attempt; it doubles after that.
var infoRetryDelay = time.Second

// fetchInfo fetches the NIP-11 document, retrying because a report without it
// drops the relay's name and supported NIPs. It returns nil if every attempt
// fails.
func fetchInfo(ctx context.Context, url string, timeout time.Duration) *nip11.RelayInformationDocument {
	delay := infoRetryDelay
	for i := 1; ; i++ {
		infoCtx, cancel := context.WithTimeout(ctx, timeout)
		info, err := nip11.Fetch(infoCtx, url)
		cancel()
		if err == nil && info.Name == "" && len(info.SupportedNIPs) == 0 {
			// Fetch ignores the HTTP status, so this may be a JSON error response.
			err = errors.New("document has no name and no supported_nips")
		}
		if err == nil {
			return &info
		}
		log.Printf("%s: nip11 attempt %d/%d: %v", url, i, infoAttempts, err)
		if i == infoAttempts {
			return nil
		}
		select {
		case <-time.After(delay):
			delay *= 2
		case <-ctx.Done():
			return nil
		}
	}
}

// probe measures a single relay: its NIP-11 document, connection round-trip
// time (rtt-open) and a stored-event read round-trip time (rtt-read).
func probe(ctx context.Context, rawURL string, timeout time.Duration) result {
	url := nostr.NormalizeURL(rawURL)
	r := result{URL: url, Network: networkOf(url)}

	// NIP-11 document (best effort; failure does not abort the probe).
	r.Info = fetchInfo(ctx, url, timeout)

	// rtt-open: time to establish the websocket connection.
	connCtx, cancel := context.WithTimeout(ctx, timeout)
	start := time.Now()
	relay, err := nostr.RelayConnect(connCtx, url)
	cancel()
	if err != nil {
		r.Err = err
		return r
	}
	r.RTTOpen = time.Since(start)
	defer relay.Close()

	// rtt-read: time to receive EOSE for a tiny stored-event query.
	readCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start = time.Now()
	sub, err := relay.Subscribe(readCtx, nostr.Filters{{Kinds: []int{1}, Limit: 1}})
	if err == nil {
		// Drain sub.Events while waiting: go-nostr dispatches messages
		// serially, so an unread EVENT blocks delivery of the following EOSE.
	loop:
		for {
			select {
			case <-sub.Events:
			case <-sub.EndOfStoredEvents:
				r.RTTRead = time.Since(start)
				r.ReadOK = true
				break loop
			case <-readCtx.Done():
				break loop
			}
		}
		sub.Close()
	}

	return r
}
