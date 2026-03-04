package health

import (
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"rsc.io/qr"

	"go.octolab.org/toolset/indexit/internal/command/apple/health/internal/syncstore"
	"go.octolab.org/toolset/indexit/internal/dashboard"
)

const applePage = "/apple/"
const healthPage = "/apple/health/"
const healthPort = 17844

//go:embed web/connection.html.tmpl
var connectionHTML string

var connectionPage = template.Must(dashboard.ParseSourcePage("health", connectionHTML))

type healthReceiver struct {
	server      *http.Server
	origin      string
	fingerprint string
	invitation  syncstore.Invitations
}

type healthDashboard struct {
	ctx       context.Context
	board     *dashboard.Dashboard
	store     syncstore.Store
	csrf      string
	mu        sync.Mutex
	preferred netip.Addr
	live      *healthReceiver
}

// RegisterDashboard manages Health reception for the service and registers its connection page when enabled.
func RegisterDashboard(ctx context.Context, board *dashboard.Dashboard) {
	store, err := healthStore()
	d := &healthDashboard{ctx: ctx, board: board, store: store, csrf: syncstore.Secret()}
	if err == nil {
		d.preferred, err = store.DashboardAddress()
	}
	if err != nil {
		logger := slog.Default()
		if board != nil {
			logger = board.Logger
		}
		logger.Warn("health: cannot read the saved receiver setting", "error", err)
	}
	if board != nil {
		board.Sources = append(board.Sources, dashboard.Source{
			Name: "Apple", Path: applePage, Description: "Connect Octopus to bring selected Health records from your iPhone.",
			Handler: http.NewCrossOriginProtection().Handler(http.HandlerFunc(d.serve)),
		})
	}
	go d.standby()
}

func (d *healthDashboard) standby() {
	defer d.stop()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		d.restore()
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *healthDashboard) restore() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.preferred.IsValid() {
		return
	}
	if !slices.Contains(lanAddresses(), d.preferred) {
		d.closeReceiver()
		return
	}
	if d.live == nil {
		_ = d.start(netip.AddrPortFrom(d.preferred, healthPort), false)
	}
}

func lanAddresses() []netip.Addr {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var result []netip.Addr
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil {
				continue
			}
			ip := prefix.Addr().Unmap()
			if ip.Is4() && ip.IsPrivate() && !slices.Contains(result, ip) {
				result = append(result, ip)
			}
		}
	}
	slices.SortFunc(result, netip.Addr.Compare)
	return result
}

// start requires d.mu. The caller chooses whether this is an explicit new setup
// or a resume of an address already approved by the user.
func (d *healthDashboard) start(address netip.AddrPort, remember bool) error {
	if d.store == "" {
		return errors.New("health data directory is unavailable")
	}
	cfg, fingerprint, err := d.store.TLS(address.Addr())
	if err != nil {
		return err
	}
	listener, err := new(net.ListenConfig).Listen(d.ctx, "tcp", address.String())
	if err != nil {
		return err
	}
	if remember {
		if err := d.store.SetDashboardAddress(address.Addr()); err != nil {
			_ = listener.Close()
			return err
		}
		d.preferred = address.Addr()
	}
	receiver := &healthReceiver{origin: "https://" + listener.Addr().String(), fingerprint: fingerprint}
	receiver.server = receiverServer(receiver.invitation.Handler(d.store))
	d.live = receiver
	go func() {
		_ = receiver.server.Serve(tls.NewListener(listener, cfg))
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.live == receiver {
			d.live = nil
		}
	}()
	return nil
}

func (d *healthDashboard) invite(address string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.live == nil {
		ip, err := netip.ParseAddr(address)
		if err != nil || !slices.Contains(lanAddresses(), ip) {
			return errors.New("choose an available private address on this Mac")
		}
		if err := d.start(netip.AddrPortFrom(ip, healthPort), true); err != nil {
			return fmt.Errorf("could not open the Health receiver; check the local address, port %d and the Health data directory", healthPort)
		}
	}
	d.live.invitation.Issue()
	return nil
}

func (d *healthDashboard) disable() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.store == "" {
		return errors.New("health data directory is unavailable")
	}
	if err := d.store.SetDashboardAddress(netip.Addr{}); err != nil {
		return err
	}
	d.preferred = netip.Addr{}
	d.closeReceiver()
	return nil
}

func (d *healthDashboard) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closeReceiver()
}

func (d *healthDashboard) closeReceiver() {
	if d.live != nil {
		_ = d.live.server.Close()
		d.live = nil
	}
}

func (d *healthDashboard) current() *healthReceiver {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.live
}

func (d *healthDashboard) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case r.URL.Path == applePage && read:
		v := d.view()
		v.Overview = true
		d.render(w, v)
	case r.URL.Path == "/apple/health" && read:
		http.Redirect(w, r, healthPage, http.StatusTemporaryRedirect)
	case r.URL.Path == healthPage+"qr" && read:
		d.qr(w)
	case r.URL.Path == healthPage && read:
		d.page(w, "")
	case r.URL.Path == healthPage && r.Method == http.MethodPost:
		d.action(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (d *healthDashboard) action(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || r.PostForm.Get("csrf") != d.csrf {
		http.Error(w, "invalid dashboard request", http.StatusForbidden)
		return
	}
	switch r.PostForm.Get("action") {
	case "pair":
		if err := d.invite(r.PostForm.Get("address")); err != nil {
			d.page(w, err.Error())
			return
		}
	case "disable":
		if err := d.disable(); err != nil {
			d.page(w, "Could not save the receiver setting. Try again.")
			return
		}
	default:
		http.Error(w, "invalid dashboard action", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, healthPage, http.StatusSeeOther)
}

type connectionView struct {
	Path, CSS, Brand, Icon, CSRF, Origin, Error string
	Addresses                                   []netip.Addr
	Expiry, Preferred                           string
	Overview                                    bool
	Navigation                                  dashboard.Navigation
}

func (d *healthDashboard) view() connectionView {
	return connectionView{
		Path: healthPage, CSS: d.board.Stylesheet(), Brand: d.board.Brand(), Icon: d.board.AppleIcon(), CSRF: d.csrf,
		Navigation: d.board.Navigation(applePage),
	}
}

func (d *healthDashboard) page(w http.ResponseWriter, message string) {
	v := d.view()
	v.Error = message
	d.mu.Lock()
	receiver, preferred := d.live, d.preferred
	d.mu.Unlock()
	if receiver != nil {
		v.Origin = receiver.origin
		if token, expires := receiver.invitation.Current(); token != "" {
			v.Expiry = expires.Local().Format("15:04:05")
		}
	} else {
		v.Addresses = lanAddresses()
		if preferred.IsValid() {
			v.Preferred = preferred.String()
		}
	}
	d.render(w, v)
}

func (d *healthDashboard) render(w http.ResponseWriter, v connectionView) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = connectionPage.Execute(w, v)
}

func (d *healthDashboard) qr(w http.ResponseWriter) {
	receiver := d.current()
	if receiver == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	token, _ := receiver.invitation.Current()
	if token == "" {
		w.WriteHeader(http.StatusGone)
		return
	}
	data, err := json.Marshal(syncstore.Invitation{Version: syncstore.Version, URL: receiver.origin, Fingerprint: receiver.fingerprint, Invitation: token})
	if err != nil {
		http.Error(w, "could not create invitation", http.StatusInternalServerError)
		return
	}
	code, err := qr.Encode(string(data), qr.M)
	if err != nil {
		http.Error(w, "could not render invitation", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(code.PNG())
}
