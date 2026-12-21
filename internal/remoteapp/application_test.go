package remoteapp

import "testing"

func TestApplicationEndpointRequiresLocalAppServer(t *testing.T) {
	for _, endpoint := range []string{"ws://127.0.0.1:27691", "ws://127.0.0.1:59900/"} {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Fatalf("%q rejected: %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{
		"ws://example.test:27691", "https://127.0.0.1:27691", "ws://127.0.0.1",
		"ws://127.0.0.1:0", "ws://127.0.0.1:65536", "ws://127.0.0.1:27691/other",
		"ws://127.0.0.1:27691?key=test", "ws://username@127.0.0.1:27691",
	} {
		if err := ValidateEndpoint(endpoint); err == nil {
			t.Errorf("%q accepted", endpoint)
		}
	}
}
