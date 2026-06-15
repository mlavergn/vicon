// Command vicon is a unified CLI for Vicohome cameras: saved-data access
// (devices, events, library) and live WebRTC streaming to disk.
//
// Authentication is via --email / --password flags (no environment variables);
// a single login yields a JWT that powers both the vicohome.io data API and the
// vicoo.tech live-streaming API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// version is the build version, injected from the VERSION file via ldflags
// (see the Makefile); it falls back to "dev" for a plain `go build`.
var version = "dev"

// CLI is the namespace for command construction and holds the credentials
// bound to the persistent --email / --password flags, shared by every command.
type CLI struct {
	email    string
	password string
}

// NewCLI returns a zero-valued CLI by value; the caller takes its address to
// build the command tree.
func NewCLI() CLI {
	return CLI{}
}

// rootCommand builds the top-level `vicon` command and wires in every
// subcommand. Persistent credential flags live here so all subcommands inherit
// them.
func (id *CLI) rootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "vicon",
		Short:         "Unified Vicohome CLI: saved data and live streaming",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.PersistentFlags().StringVar(&id.email, "email", "", "account email (required)")
	root.PersistentFlags().StringVar(&id.password, "password", "", "account password (required)")

	root.AddCommand(id.versionCommand())
	root.AddCommand(id.loginCommand())
	root.AddCommand(id.devicesCommand())
	root.AddCommand(id.eventsCommand())
	root.AddCommand(id.streamCommand())
	return root
}

// versionCommand prints the build version (no credentials required).
func (id *CLI) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), version)
			return nil
		},
	}
}

// auth builds an AuthClient from the persistent credential flags, requiring both.
func (id *CLI) auth() (AuthClient, error) {
	if id.email == "" || id.password == "" {
		return AuthClient{}, fmt.Errorf("--email and --password are required")
	}
	return NewAuthClient(id.email, id.password), nil
}

// loginCommand verifies credentials and warms the token cache.
func (id *CLI) loginCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Verify credentials and cache an auth token",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := id.auth()
			if err != nil {
				return err
			}
			if _, err := client.authenticate(); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Login successful; token cached at ~/.vicon/auth.json")
			return nil
		},
	}
}

// devicesCommand builds the `devices` subtree: list and get.
func (id *CLI) devicesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List and inspect cameras on the account",
	}

	var listFormat string
	list := &cobra.Command{
		Use:   "list",
		Short: "List all devices",
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			devices, err := NewVicoClient(auth).devices()
			if err != nil {
				return err
			}
			return NewOutputWriter(listFormat, cmd.OutOrStdout()).devices(devices)
		},
	}
	list.Flags().StringVar(&listFormat, "format", "table", "output format: table|json")

	var getFormat string
	get := &cobra.Command{
		Use:   "get <serial>",
		Short: "Get details for a single device",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			device, err := NewVicoClient(auth).device(args[0])
			if err != nil {
				return err
			}
			return NewOutputWriter(getFormat, cmd.OutOrStdout()).device(device)
		},
	}
	get.Flags().StringVar(&getFormat, "format", "table", "output format: table|json")

	cmd.AddCommand(list, get)
	return cmd
}

// eventsCommand builds the `events` subtree: list, get, search, download.
func (id *CLI) eventsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events",
		Short: "List, search, and download library events",
	}

	var listStart, listEnd, listFormat string
	list := &cobra.Command{
		Use:   "list",
		Short: "List recent events (default: last 24h)",
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			events, err := NewVicoClient(auth).events(listStart, listEnd)
			if err != nil {
				return err
			}
			return NewOutputWriter(listFormat, cmd.OutOrStdout()).events(events)
		},
	}
	list.Flags().StringVar(&listStart, "start", "", "start time (\"2006-01-02 15:04:05\" or RFC3339)")
	list.Flags().StringVar(&listEnd, "end", "", "end time (\"2006-01-02 15:04:05\" or RFC3339)")
	list.Flags().StringVar(&listFormat, "format", "table", "output format: table|json")

	var getFormat string
	get := &cobra.Command{
		Use:   "get <traceId>",
		Short: "Get details for a single event",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			event, err := NewVicoClient(auth).event(args[0])
			if err != nil {
				return err
			}
			return NewOutputWriter(getFormat, cmd.OutOrStdout()).event(event)
		},
	}
	get.Flags().StringVar(&getFormat, "format", "table", "output format: table|json")

	var searchField, searchValue, searchStart, searchEnd, searchFormat string
	search := &cobra.Command{
		Use:   "search",
		Short: "Search events by field within a time range",
		RunE: func(cmd *cobra.Command, args []string) error {
			if searchField == "" || searchValue == "" {
				return fmt.Errorf("--field and --value are required")
			}
			auth, err := id.auth()
			if err != nil {
				return err
			}
			events, err := NewVicoClient(auth).searchEvents(searchField, searchValue, searchStart, searchEnd)
			if err != nil {
				return err
			}
			return NewOutputWriter(searchFormat, cmd.OutOrStdout()).events(events)
		},
	}
	search.Flags().StringVar(&searchField, "field", "", "field: serialNumber|deviceName|birdName")
	search.Flags().StringVar(&searchValue, "value", "", "value to match")
	search.Flags().StringVar(&searchStart, "start", "", "start time (\"2006-01-02 15:04:05\" or RFC3339)")
	search.Flags().StringVar(&searchEnd, "end", "", "end time (\"2006-01-02 15:04:05\" or RFC3339)")
	search.Flags().StringVar(&searchFormat, "format", "table", "output format: table|json")

	var downloadOutput string
	var downloadForce bool
	download := &cobra.Command{
		Use:   "download <traceId>",
		Short: "Download an event's recorded clip to disk",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			path, err := NewClipDownloader(NewVicoClient(auth)).download(args[0], downloadOutput, downloadForce)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Downloaded %s\n", path)
			return nil
		},
	}
	download.Flags().StringVar(&downloadOutput, "output", "", "output file (default: <traceId>.mp4)")
	download.Flags().BoolVar(&downloadForce, "force", false, "overwrite the output file if it exists")

	cmd.AddCommand(list, get, search, download)
	return cmd
}

// streamCommand builds the `stream` command: live WebRTC video saved to disk.
func (id *CLI) streamCommand() *cobra.Command {
	var output, size, resolution string
	var raw, force bool
	cmd := &cobra.Command{
		Use:   "stream <serial>",
		Short: "Record a live camera stream to disk (stop with Ctrl-C)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			auth, err := id.auth()
			if err != nil {
				return err
			}
			return id.stream(cmd, auth, args[0], output, size, resolution, raw, force)
		},
	}
	cmd.Flags().StringVar(&output, "output", "", "output file (default: <serial>-<timestamp>.mp4)")
	cmd.Flags().StringVar(&size, "size", "high", "requested stream quality: high|medium|low (the camera may downgrade)")
	cmd.Flags().StringVar(&resolution, "resolution", "2304x1296", "requested resolution, e.g. 2304x1296|1280x720|640x360")
	cmd.Flags().BoolVar(&raw, "raw", false, "write raw Annex-B .h264 instead of muxing to .mp4")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite the output file if it exists")
	return cmd
}

// stream runs a live session: authenticate, fetch the ticket, open the recorder,
// wire peer/signaling, and record until SIGINT or the camera drops (onPeerOut).
func (id *CLI) stream(cmd *cobra.Command, auth AuthClient, serial, output, size, resolution string, raw, force bool) error {
	token, err := auth.authenticate()
	if err != nil {
		return err
	}

	log.SetOutput(os.Stderr)
	log.SetFlags(log.Ltime | log.Lmicroseconds)

	ticket, err := NewTicketClient().fetchTicket(token, serial)
	var authErr TicketAuthError
	if errors.As(err, &authErr) {
		// The cached token was rejected server-side (e.g. account kicked by a
		// newer session). Mirror the data API's behavior: drop it, re-login,
		// and retry the fetch once with a fresh token.
		log.Printf("[stream] token rejected (%s); re-logging in", authErr.msg)
		token, err = auth.forceLogin()
		if err != nil {
			return err
		}
		ticket, err = NewTicketClient().fetchTicket(token, serial)
	}
	if err != nil {
		return fmt.Errorf("fetch ticket: %w", err)
	}
	log.Printf("[stream] ticket obtained: id=%s signal=%s", ticket.ID, ticket.SignalServer)

	if output == "" {
		output = id.defaultStreamPath(serial, raw)
	}
	recorder, err := NewStreamRecorder(output, raw, force)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("[stream] received %s, shutting down", sig)
		cancel()
	}()

	peer, err := NewWebRTCPeer(ticket.ICEServers, serial, size, resolution)
	if err != nil {
		recorder.close()
		return fmt.Errorf("create peer: %w", err)
	}
	if err := peer.addTransceivers(); err != nil {
		recorder.close()
		peer.close()
		return fmt.Errorf("add transceivers: %w", err)
	}
	peer.setOnSample(recorder.sample)
	peer.setOnAudio(recorder.audioSample)
	peer.setOnFailed(cancel)

	viewer := NewStreamViewer(peer, cancel)
	sc := NewSignalClient(ticket, serial, viewer)
	viewer.setSignaler(sc)
	peer.setOnICECandidate(func(sdpMid string, sdpMLineIndex int, candidate string) {
		sc.sendICECandidate(sdpMid, sdpMLineIndex, candidate)
	})

	if err := sc.connect(); err != nil {
		recorder.close()
		peer.close()
		return fmt.Errorf("signal connect: %w", err)
	}

	<-ctx.Done()
	peer.close()
	sc.close()
	if err := recorder.close(); err != nil {
		return err
	}
	if !recorder.wrote() {
		return fmt.Errorf("no video received from camera (the stream did not connect); nothing saved")
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Saved %s\n", output)
	return nil
}

// defaultStreamPath builds the default output filename for a live recording.
func (id *CLI) defaultStreamPath(serial string, raw bool) string {
	ext := ".mp4"
	if raw {
		ext = ".h264"
	}
	return fmt.Sprintf("%s-%d%s", serial, time.Now().Unix(), ext)
}

func main() {
	cli := NewCLI()
	root := cli.rootCommand()
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
