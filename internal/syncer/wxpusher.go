package syncer

import (
	"context"
	"fmt"
	"net/http"

	protocol "github.com/arkurl/mallowen-protocol"
)

// WxPusherConfig reads the relay's WxPusher reminder configuration.
func (c *Client) WxPusherConfig(ctx context.Context) (protocol.WxPusherConfig, error) {
	var cfg protocol.WxPusherConfig
	if err := c.doJSON(ctx, http.MethodGet, "/v1/wxpusher/config", nil, &cfg); err != nil {
		return protocol.WxPusherConfig{}, err
	}
	return cfg, nil
}

// PutWxPusherConfig updates the relay's WxPusher reminder configuration.
func (c *Client) PutWxPusherConfig(ctx context.Context, update protocol.WxPusherConfigUpdate) (protocol.WxPusherConfig, error) {
	var cfg protocol.WxPusherConfig
	if err := c.doJSON(ctx, http.MethodPut, "/v1/wxpusher/config", update, &cfg); err != nil {
		return protocol.WxPusherConfig{}, err
	}
	return cfg, nil
}

// WxPusherTest asks the relay to send a test WxPusher push.
func (c *Client) WxPusherTest(ctx context.Context) error {
	if err := c.doJSON(ctx, http.MethodPost, "/v1/wxpusher/test", nil, nil); err != nil {
		return fmt.Errorf("sync: test wxpusher: %w", err)
	}
	return nil
}
