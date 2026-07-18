package subscription

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/NIDJEL/vless-vpn/internal/model"
)

const maxPayloadSize = 2 << 20

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{httpClient: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) Fetch(ctx context.Context, item model.Subscription) ([]model.Profile, []error, error) {
	if err := item.Validate(); err != nil {
		return nil, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("User-Agent", "VlessVPN/1.0")
	request.Header.Set("Accept", "text/plain, application/octet-stream;q=0.9, */*;q=0.1")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("subscription returned HTTP %d", response.StatusCode)
	}
	limited := io.LimitReader(response.Body, maxPayloadSize+1)
	payload, err := io.ReadAll(limited)
	if err != nil {
		return nil, nil, err
	}
	if len(payload) > maxPayloadSize {
		return nil, nil, fmt.Errorf("subscription is larger than %d bytes", maxPayloadSize)
	}
	profiles, parseErrors := ParsePayload(payload, item.ID)
	if len(profiles) == 0 {
		return nil, parseErrors, errorsJoin(parseErrors)
	}
	return profiles, parseErrors, nil
}

func errorsJoin(items []error) error {
	if len(items) == 0 {
		return fmt.Errorf("subscription contains no supported VLESS profiles")
	}
	return items[0]
}
