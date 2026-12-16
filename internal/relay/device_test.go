package relay

import (
	"context"
	"net/http"
	"testing"

	"github.com/arkurl/Mallowen/internal/syncer"
)

func TestDeviceListCurrentAndRename(t *testing.T) {
	ctx := context.Background()
	_, device, ts, _ := newTestRelay(t, 0)
	client := testClient(t, ts.URL, "test-token")

	list, err := client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Devices) != 1 || !list.Devices[0].Current || list.Devices[0].ID != device.ID {
		t.Fatalf("devices = %+v", list.Devices)
	}

	if err := client.RenameDevice(ctx, device.ID, "  MacBook Pro  "); err != nil {
		t.Fatal(err)
	}
	list, err = client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list.Devices[0].Name != "MacBook Pro" {
		t.Fatalf("renamed device = %+v", list.Devices[0])
	}

	err = client.RenameDevice(ctx, device.ID, "   ")
	var api *syncer.APIError
	if err == nil || !asAPIError(err, &api) || api.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty rename error = %v", err)
	}
	err = client.RenameDevice(ctx, "missing", "Other")
	if err == nil || !asAPIError(err, &api) || api.StatusCode != http.StatusNotFound {
		t.Fatalf("missing device rename error = %v", err)
	}
}

func asAPIError(err error, target **syncer.APIError) bool {
	api, ok := err.(*syncer.APIError)
	if ok {
		*target = api
	}
	return ok
}
