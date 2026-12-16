package main

// Options are the settings of one helper run that change the switches.
type Options struct {
	// GPU lets Chromium use the host's GPU (NVN_WINDOW_GPU=1, REQ-CLI-018).
	GPU bool
	// Wayland selects Chromium's Wayland backend: only WAYLAND_DISPLAY set.
	Wayland bool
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
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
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
