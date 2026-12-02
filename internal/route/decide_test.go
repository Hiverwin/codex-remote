package route

import "testing"

func TestAcceptsResponsesStatus(t *testing.T) {
	t.Parallel()

	for _, code := range []int{200, 201, 204, 299, 401} {
		if !AcceptsResponsesStatus(code) {
			t.Errorf("AcceptsResponsesStatus(%d) = false, want true", code)
		}
	}
	for _, code := range []int{0, 301, 400, 403, 404, 429, 500, 503} {
		if AcceptsResponsesStatus(code) {
			t.Errorf("AcceptsResponsesStatus(%d) = true, want false", code)
		}
	}
}

func TestDecide(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input Input
		want  Plan
	}{
		{
			name:  "remote can connect directly",
			input: Input{RemoteStatus: 401},
			want:  Plan{Mode: DirectRemote},
		},
		{
			name:  "use local direct route",
			input: Input{RemoteStatus: 403, LocalDirectStatus: 401},
			want:  Plan{Mode: ReverseSOCKS},
		},
		{
			name: "forward local HTTP proxy",
			input: Input{
				RemoteStatus: 403, LocalDirectStatus: 403,
				Proxy: Proxy{Kind: HTTPProxy, Address: "127.0.0.1:7890", Status: 401},
			},
			want: Plan{Mode: ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		},
		{
			name: "forward local SOCKS proxy",
			input: Input{
				RemoteStatus: 0, LocalDirectStatus: 0,
				Proxy: Proxy{Kind: SOCKS5Proxy, Address: "127.0.0.1:7891", Status: 204},
			},
			want: Plan{Mode: ReverseSOCKSProxy, LocalProxy: "127.0.0.1:7891"},
		},
		{
			name:  "reject a proxy returning 403",
			input: Input{Proxy: Proxy{Kind: HTTPProxy, Address: "127.0.0.1:7890", Status: 403}},
			want:  Plan{Mode: Unavailable},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Decide(tt.input); got != tt.want {
				t.Fatalf("Decide() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
