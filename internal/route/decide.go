package route

// Mode is the network strategy used by the remote Codex process.
type Mode string

const (
	DirectRemote      Mode = "direct-remote"
	ReverseSOCKS      Mode = "reverse-dynamic-socks"
	ReverseHTTP       Mode = "reverse-http-proxy"
	ReverseSOCKSProxy Mode = "reverse-socks-proxy"
	Unavailable       Mode = "unavailable"
)

type ProxyKind string

const (
	HTTPProxy   ProxyKind = "http"
	SOCKS5Proxy ProxyKind = "socks5"
)

type Proxy struct {
	Kind    ProxyKind `json:"kind"`
	Address string    `json:"address"`
	Status  int       `json:"responses_status"`
}

type Input struct {
	RemoteStatus      int   `json:"remote_status"`
	LocalDirectStatus int   `json:"local_direct_status"`
	Proxy             Proxy `json:"proxy"`
}

type Plan struct {
	Mode       Mode   `json:"mode"`
	LocalProxy string `json:"local_proxy,omitempty"`
}

// AcceptsResponsesStatus follows the project's intentionally strict rule:
// authentication failures prove reachability, while policy failures do not.
func AcceptsResponsesStatus(code int) bool {
	return code == 401 || code >= 200 && code <= 299
}

func Decide(input Input) Plan {
	if AcceptsResponsesStatus(input.RemoteStatus) {
		return Plan{Mode: DirectRemote}
	}
	if AcceptsResponsesStatus(input.LocalDirectStatus) {
		return Plan{Mode: ReverseSOCKS}
	}
	if !AcceptsResponsesStatus(input.Proxy.Status) || input.Proxy.Address == "" {
		return Plan{Mode: Unavailable}
	}
	switch input.Proxy.Kind {
	case HTTPProxy:
		return Plan{Mode: ReverseHTTP, LocalProxy: input.Proxy.Address}
	case SOCKS5Proxy:
		return Plan{Mode: ReverseSOCKSProxy, LocalProxy: input.Proxy.Address}
	default:
		return Plan{Mode: Unavailable}
	}
}
