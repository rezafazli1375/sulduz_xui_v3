package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const dayMs = int64(24 * 60 * 60 * 1000)

// seedRenewClient puts one client on a fresh inbound with the given deadline and
// returns the inbound id. The traffic row carries the deadline because that is
// the column BulkRenewTo reads and writes.
func seedRenewClient(t *testing.T, svc *ClientService, port int, email, subID, uuid string, expiry int64) int {
	t.Helper()
	c := model.Client{
		Email:      email,
		ID:         uuid,
		SubID:      subID,
		Enable:     true,
		TotalGB:    500,
		ExpiryTime: expiry,
	}
	ib := mkInbound(t, port, model.VLESS, clientsSettings(t, []model.Client{c}))
	if err := svc.SyncInbound(nil, ib.Id, []model.Client{c}); err != nil {
		t.Fatalf("seed linkage: %v", err)
	}
	mkTraffic(t, ib.Id, email, 40, 60, 500, expiry, true)
	return ib.Id
}

// withinWindow reports whether got sits between the two bounds computed around
// the call, so the assertion does not depend on the exact millisecond.
func withinWindow(got, from, to int64) bool { return got >= from && got <= to }

// TestBulkRenewTo_MovesExpiredClientToAbsoluteDeadline is the core of the
// traffic-reset renewal: a client that expired weeks ago must land on
// now+days in every place the deadline lives (enforcement row, record, inbound
// settings JSON), not merely get a delta added to its old date.
func TestBulkRenewTo_MovesExpiredClientToAbsoluteDeadline(t *testing.T) {
	setupBulkDB(t)
	svc := &ClientService{}
	inboundSvc := &InboundService{}

	const email = "renew1@x"
	inboundId := seedRenewClient(t, svc, 53101, email, "sr1", "aaaaaaaa-0000-0000-0000-0000000000a1", time.Now().UnixMilli()-40*dayMs)

	before := time.Now().UnixMilli()
	res, _, err := svc.BulkRenewTo(inboundSvc, []string{email}, 180)
	after := time.Now().UnixMilli()
	if err != nil {
		t.Fatalf("BulkRenewTo: %v", err)
	}
	if res.Adjusted != 1 {
		t.Fatalf("expected 1 renewed, got %d (skipped=%v)", res.Adjusted, res.Skipped)
	}
	lo, hi := before+180*dayMs, after+180*dayMs

	if got := trafficOf(t, email).ExpiryTime; !withinWindow(got, lo, hi) {
		t.Fatalf("client_traffics.expiry_time = %d, want %d..%d", got, lo, hi)
	}
	if got := lookupClientRecord(t, email).ExpiryTime; !withinWindow(got, lo, hi) {
		t.Fatalf("client record expiry = %d, want %d..%d", got, lo, hi)
	}
	c, ok := settingsClient(t, inboundId, email)
	if !ok {
		t.Fatalf("client %q missing from inbound settings JSON", email)
	}
	if !withinWindow(c.ExpiryTime, lo, hi) {
		t.Fatalf("inbound JSON expiryTime = %d, want %d..%d", c.ExpiryTime, lo, hi)
	}
	// Renewal touches the deadline only — usage and quota must survive.
	tr := trafficOf(t, email)
	if tr.Up != 40 || tr.Down != 60 || tr.Total != 500 {
		t.Fatalf("renewal changed counters: up=%d down=%d total=%d, want 40/60/500", tr.Up, tr.Down, tr.Total)
	}
}

// TestBulkRenewTo_LeavesUnlimitedAndDelayedClientsAlone pins the two skip
// cases: turning an unlimited plan into a 180-day one, or starting the clock on
// a delayed-start client, would both change what the customer bought.
func TestBulkRenewTo_LeavesUnlimitedAndDelayedClientsAlone(t *testing.T) {
	setupBulkDB(t)
	svc := &ClientService{}
	inboundSvc := &InboundService{}

	const unlimited, delayed = "renew2@x", "renew3@x"
	// A delayed-start client is stored as a negative deadline (the clock starts on
	// first use); a past timestamp would be an ordinary expired client instead.
	delay := -30 * dayMs
	seedRenewClient(t, svc, 53102, unlimited, "sr2", "aaaaaaaa-0000-0000-0000-0000000000a2", 0)
	seedRenewClient(t, svc, 53103, delayed, "sr3", "aaaaaaaa-0000-0000-0000-0000000000a3", delay)

	res, _, err := svc.BulkRenewTo(inboundSvc, []string{unlimited, delayed}, 180)
	if err != nil {
		t.Fatalf("BulkRenewTo: %v", err)
	}
	if res.Adjusted != 0 {
		t.Fatalf("expected 0 renewed, got %d", res.Adjusted)
	}
	reasons := map[string]string{}
	for _, s := range res.Skipped {
		reasons[s.Email] = s.Reason
	}
	if reasons[unlimited] != "unlimited expiry" {
		t.Fatalf("%s skipped with %q, want \"unlimited expiry\"", unlimited, reasons[unlimited])
	}
	if reasons[delayed] != "delayed start" {
		t.Fatalf("%s skipped with %q, want \"delayed start\"", delayed, reasons[delayed])
	}
	if got := trafficOf(t, unlimited).ExpiryTime; got != 0 {
		t.Fatalf("unlimited client got a deadline: %d", got)
	}
	if got := trafficOf(t, delayed).ExpiryTime; got != delay {
		t.Fatalf("delayed-start client moved: %d, want %d", got, delay)
	}
}

func TestBulkRenewTo_RejectsNonPositiveDays(t *testing.T) {
	setupBulkDB(t)
	svc := &ClientService{}
	for _, days := range []int{0, -1} {
		if _, _, err := svc.BulkRenewTo(&InboundService{}, []string{"anything"}, days); err == nil {
			t.Fatalf("BulkRenewTo with days=%d must fail instead of clearing expiries", days)
		}
	}
}

// TestResetTrafficLeavesExpiryAlone guards the boundary the scheduled reset
// depends on: periodic_traffic_reset_job calls these service functions directly,
// and an automatic reset must never extend a subscription. The renewal lives in
// the panel's reset handlers, not here.
func TestResetTrafficLeavesExpiryAlone(t *testing.T) {
	setupBulkDB(t)
	svc := &ClientService{}
	inboundSvc := &InboundService{}

	const expired, untouched = "renw4@x", "renw5@x"
	expiry := time.Now().UnixMilli() - 20*dayMs
	seedRenewClient(t, svc, 53104, expired, "sr4", "aaaaaaaa-0000-0000-0000-0000000000a4", expiry)
	seedRenewClient(t, svc, 53105, untouched, "sr5", "aaaaaaaa-0000-0000-0000-0000000000a5", expiry)

	if _, err := svc.ResetTrafficByEmail(inboundSvc, expired); err != nil {
		t.Fatalf("ResetTrafficByEmail: %v", err)
	}
	if _, err := svc.BulkResetTraffic(inboundSvc, []string{untouched}); err != nil {
		t.Fatalf("BulkResetTraffic: %v", err)
	}
	for _, email := range []string{expired, untouched} {
		if got := trafficOf(t, email); got.Up != 0 || got.Down != 0 {
			t.Fatalf("%s: reset did not zero counters (up=%d down=%d)", email, got.Up, got.Down)
		}
		if got := trafficOf(t, email).ExpiryTime; got != expiry {
			t.Fatalf("%s: automatic-reset path moved expiry to %d, want %d", email, got, expiry)
		}
	}
	// The inbound JSON is what a remote node enforces, so it must be untouched too.
	for _, pair := range []struct {
		inboundId int
		email     string
	}{{53104, expired}, {53105, untouched}} {
		var ib model.Inbound
		if err := database.GetDB().Where("port = ?", pair.inboundId).First(&ib).Error; err != nil {
			t.Fatalf("load inbound %d: %v", pair.inboundId, err)
		}
		if c, _ := settingsClient(t, ib.Id, pair.email); c.ExpiryTime != expiry {
			t.Fatalf("%s: inbound JSON expiry moved to %d, want %d", pair.email, c.ExpiryTime, expiry)
		}
	}
}
