package main

import "strings"

// Options are the settings of one helper run that change the switches.
type Options struct {
	// GPU lets Chromium use the host's GPU (NVN_WINDOW_GPU=1, REQ-CLI-018).
	GPU bool
	// Wayland selects Chromium's Wayland backend: only WAYLAND_DISPLAY set.
	Wayland bool
	// Host is the host of the launch URL (127.0.0.1 or ::1, as
	// ParseLaunchURL allows), the only one the resolver rule lets through.
	// Empty means 127.0.0.1.
	Host string
}

// resolverRule maps every host name and IP literal to "not found" except
// the session's own host (REQ-CLI-017). An IPv6 host is excluded in both
// its bare and bracketed forms, since Chromium matches the rule against
// either, depending on the caller.
func resolverRule(host string) string {
	switch host {
	case "", "localhost":
		host = "127.0.0.1"
	}
	rule := "MAP * ~NOTFOUND, EXCLUDE " + host
	if strings.Contains(host, ":") {
		rule += ", EXCLUDE [" + host + "]"
	}
	return rule
}

// disabledFeatures are Chromium features that may contact a remote host
// or are not needed by a window that shows only nvn's pages (REQ-CLI-017).
var disabledFeatures = []string{
	"AutofillServerCommunication",
	"CertificateTransparencyComponentUpdater",
	"DialMediaRouteProvider",
	"GlobalMediaControls",
	"InterestFeedContentSuggestions",
	"MediaRouter",
	"OptimizationHints",
	"PrivacySandboxSettings4",
	"SafeBrowsingEnhancedProtection",
	"Translate",
	"WebRtcHideLocalIpsWithMdns",
}

// Switches returns the Chromium switches the helper sets itself in
// on_before_command_line_processing; CEF reads no switch from the command
// line (command_line_args_disabled, REQ-CLI-022).
func Switches(o Options) []string {
	s := []string{
		// REQ-CLI-017: no proxy lookup, no background network.
		"--no-proxy-server",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-client-side-phishing-detection",
		"--disable-default-apps",
		"--disable-domain-reliability",
		"--disable-sync",
		"--disable-spell-checking",
		"--disable-breakpad",
		"--no-pings",
		"--dns-prefetch-disable",
		// No host name is ever resolved: nvn's server is reached by its
		// IP address, and the packet capture of the window smoke tests
		// found the component updater contacting update.googleapis.com
		// and clients2.google.com despite --disable-component-update.
		"--host-resolver-rules=" + resolverRule(o.Host),
		"--metrics-recording-only",
		"--no-default-browser-check",
		"--no-first-run",
		// No keyring through D-Bus: the profile is in memory anyway.
		"--password-store=basic",
		"--use-mock-keychain",
		"--disable-features=" + join(disabledFeatures),
		// REQ-CLI-018: no audio device opened, and nothing played.
		"--disable-audio-output",
		"--mute-audio",
	}
	if !o.GPU {
		s = append(s, "--disable-gpu", "--disable-gpu-compositing")
	}
	if o.Wayland {
		s = append(s, "--ozone-platform=wayland")
	} else {
		s = append(s, "--ozone-platform=x11")
	}
	return s
}

func join(a []string) string {
	out := ""
	for i, x := range a {
		if i > 0 {
			out += ","
		}
		out += x
	}
	return out
}
