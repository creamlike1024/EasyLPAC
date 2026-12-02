package euiccsvc

// Every card operation over go-ccid and a simulated reader shaped like the
// ACS ACR38U-CCID the Android builds are tested with: TPDU level, its
// dwFeatures and message length, a T=0-only eUICC with the ATR of the
// test card, responses split into 64-byte USB packets, and a time
// extension before each answer. Writes and the download go through the
// same libeuicc and go-ccid code as on a phone, without a phone.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	ccid "github.com/creamlike1024/go-ccid"
	"github.com/creamlike1024/go-ccid/ccidtest"

	"EasyLPAC/internal/lpa"
	"EasyLPAC/internal/testcard"
	"EasyLPAC/internal/testsmdp"
	"EasyLPAC/internal/transport"
	"EasyLPAC/internal/transport/ccidusb"
)

// acr38uATR is the ATR of the T=0 eUICC tested in the ACR38U (TA1 0x96).
var acr38uATR = []byte{
	0x3B, 0x9F, 0x96, 0x80, 0x3F, 0xC7, 0x82, 0x80, 0x31, 0xE0, 0x73, 0xFE,
	0x21, 0x1B, 0x67, 0x48, 0x81, 0x16, 0x86, 0x98, 0x6A, 0x00, 0xD9,
}

// acr38uOptions is the ACR38U's descriptor (dwFeatures 0x00010030: TPDU
// level, automatic clock and baud rate; 271-byte messages) on full-speed
// USB.
var acr38uOptions = ccidtest.Options{
	Level:            ccid.LevelTPDU,
	Features:         ccid.FeatureAutoClock | ccid.FeatureAutoBaud,
	MaxMessageLength: 271,
	Protocols:        1, // T=0 only, as the card
	ChunkSize:        64,
	TimeExtensions:   1,
}

// tapeTransport records the bytes of every transfer, as they go over USB.
type tapeTransport struct {
	ccid.Transport
	tape *tape
}

type tape struct {
	mu    sync.Mutex
	lines []string
}

func (t *tape) add(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, fmt.Sprintf(format, args...))
}

func (t tapeTransport) Write(ctx context.Context, p []byte) error {
	t.tape.add("> %x", p)
	return t.Transport.Write(ctx, p)
}

func (t tapeTransport) Read(ctx context.Context, p []byte) (int, error) {
	n, err := t.Transport.Read(ctx, p)
	if err != nil {
		t.tape.add("< error %v", err)
	} else {
		t.tape.add("< %x", p[:n])
	}
	return n, err
}

type tapeSource struct {
	freshSource
	tape *tape
}

func (s *tapeSource) Open(ctx context.Context, id string) (ccid.Transport, ccid.Descriptor, error) {
	tr, d, err := s.freshSource.Open(ctx, id)
	s.tape.add("open %s", id)
	return tapeTransport{tr, s.tape}, d, err
}

func TestCCIDAllOperationsACR38U(t *testing.T) {
	card := &channelCard{atr: acr38uATR, es10: &testcard.Card{Download: true, InstallNotificationSeq: 42}}
	tp := &tape{}
	smdp := testsmdp.New(t)
	svc, err := New(Config{
		Backend:    ccidusb.New(&tapeSource{freshSource{card: card, o: acr38uOptions}, tp}),
		Device:     transport.DeviceConfig{BackendID: "ccid", CCID: &transport.CCIDConfig{Reader: "sim0"}},
		AID:        testcard.AID,
		HTTPClient: smdp.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	step := func(name string, f func() error) {
		t.Helper()
		tp.add("# %s", name)
		if err := f(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	step("chip info", func() error {
		info, err := svc.ChipInfo(ctx)
		if err == nil && info.EidValue != strings.ToLower("890102030405060708090A0B0C0D0E0F") {
			err = fmt.Errorf("EID %q", info.EidValue)
		}
		return err
	})
	step("profiles", func() error {
		p, err := svc.ProfileList(ctx)
		if err == nil && (len(p) != 2 || p[0].Iccid != testcard.ICCID) {
			err = fmt.Errorf("profiles %+v", p)
		}
		return err
	})
	step("notifications", func() error {
		n, err := svc.NotificationList(ctx)
		if err == nil && (len(n) != 1 || n[0].SeqNumber != 7) {
			err = fmt.Errorf("notifications %+v", n)
		}
		return err
	})
	step("enable", func() error { return svc.ProfileEnable(ctx, testcard.ICCID) })
	step("disable", func() error { return svc.ProfileDisable(ctx, testcard.ICCID) })
	step("nickname", func() error { return svc.ProfileNickname(ctx, testcard.ICCID, "nick") })
	step("default smdp", func() error { return svc.ChipDefaultSmdp(ctx, "smdp.example.com") })
	step("delete", func() error { return svc.ProfileDelete(ctx, testcard.ICCID) })
	step("notification process", func() error { return svc.NotificationProcess(ctx, 7, true) })
	step("download", func() error {
		out, err := svc.ProfileDownload(ctx, lpa.DownloadRequest{
			PullInfo: lpa.PullInfo{SMDP: smdp.Address(), MatchID: "MATCH-1", IMEI: "351234567890123"},
		})
		if err == nil && (out == nil || out.Notification == nil || out.Notification.SeqNumber != 42) {
			err = fmt.Errorf("outcome %+v", out)
		}
		return err
	})

	for _, tag := range []uint16{0xBF31, 0xBF32, 0xBF29, 0xBF3F, 0xBF33, 0xBF30, 0xBF38, 0xBF21} {
		seen := false
		for _, req := range card.es10.Requests {
			seen = seen || testcard.HasTag(req, tag)
		}
		if !seen {
			t.Errorf("tag %04X never reached the card", tag)
		}
	}
	if card.open == 0 || card.open != card.closed {
		t.Errorf("unbalanced channels: %d opened, %d closed", card.open, card.closed)
	}
	if out := os.Getenv("EASYLPAC_CCID_TAPE"); out != "" {
		if err := os.WriteFile(out, []byte(strings.Join(tp.lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d USB transfers", len(tp.lines))
}
