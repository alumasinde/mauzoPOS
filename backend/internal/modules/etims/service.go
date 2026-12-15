package etims

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	mrand "math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"mauzo/internal/core/httpx"
	"mauzo/pkg/receiptfmt"
	"mauzo/pkg/taxcalc"
)

// Rates resolves the tax rates in force on a day.
type Rates interface {
	RatesAt(ctx context.Context, at time.Time) (map[string]decimal.Decimal, error)
}

// Errors shown to the back office.
var (
	ErrNoDevice      = httpx.NewError(404, "etims_no_device", "eTIMS is not set up for this branch.")
	ErrNotActive     = httpx.NewError(409, "etims_not_initialised", "Initialise the device with KRA first.")
	ErrIdentityFixed = httpx.NewError(409, "etims_identity_locked",
		"This device has already sent invoices to KRA; its PIN, branch id, serial and environment can no longer change.")
	ErrNoKey = httpx.NewError(500, "etims_no_key", "ENCRYPTION_KEY is not configured on the server.")
)

var (
	kraPIN   = regexp.MustCompile(`^[AP][0-9]{9}[A-Z]$`)
	bhfIDRe  = regexp.MustCompile(`^[0-9]{2}$`)
	serialRe = regexp.MustCompile(`^[A-Za-z0-9._\-/]{1,100}$`)
)

// Service runs the eTIMS integration.
type Service struct {
	db       *sqlx.DB
	repo     *Repo
	aead     cipher.AEAD
	override string // OSCU base URL override (ETIMS_BASE_URL)
	rates    Rates
	log      *slog.Logger
	now      func() time.Time
	clients  func(base string) *Client
}

// NewService builds the service. key encrypts the communication keys at rest.
func NewService(conn *sqlx.DB, repo *Repo, key, baseOverride string, rates Rates, log *slog.Logger) (*Service, error) {
	s := &Service{db: conn, repo: repo, override: strings.TrimSpace(baseOverride), rates: rates, log: log,
		now: time.Now, clients: NewClient}
	if key != "" {
		k := sha256.Sum256([]byte("mauzo-etims:" + key))
		block, err := aes.NewCipher(k[:])
		if err != nil {
			return nil, err
		}
		if s.aead, err = cipher.NewGCM(block); err != nil {
			return nil, err
		}
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s, nil
}

func (s *Service) seal(plain string) ([]byte, error) {
	if s.aead == nil {
		return nil, ErrNoKey
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, []byte(plain), nil), nil
}

func (s *Service) open(sealed []byte) (string, error) {
	if s.aead == nil {
		return "", ErrNoKey
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("etims: stored communication key is corrupt")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return "", errors.New("etims: cannot decrypt the communication key (ENCRYPTION_KEY changed?)")
	}
	return string(plain), nil
}

func (s *Service) client(d Device) *Client { return s.clients(BaseURL(d.Environment, s.override)) }

func (s *Service) auth(d Device) (Auth, error) {
	a := Auth{TIN: d.TIN, BhfID: d.BhfID}
	if len(d.CmcKey) == 0 {
		return a, ErrNotActive
	}
	key, err := s.open(d.CmcKey)
	if err != nil {
		return a, err
	}
	a.CmcKey = key
	return a, nil
}

// ---- device setup --------------------------------------------------------------

// ConfigInput is a branch's device identity.
type ConfigInput struct {
	Environment  string `json:"environment"`
	TIN          string `json:"tin"`
	BhfID        string `json:"bhf_id"`
	DeviceSerial string `json:"device_serial"`
	// CmcKey/CUID: only when KRA already initialised this device elsewhere
	// (initialisation then answers 902 without the key).
	CmcKey string `json:"cmc_key,omitempty"`
	CUID   string `json:"cu_id,omitempty"`
}

// Configure saves a branch's device identity.
func (s *Service) Configure(ctx context.Context, tenantID uint64, branchPub string, in ConfigInput) (Device, error) {
	b, err := s.repo.BranchByPublicID(ctx, tenantID, branchPub)
	if err != nil {
		return Device{}, httpx.ErrNotFound
	}
	in.Environment = strings.ToLower(strings.TrimSpace(in.Environment))
	in.TIN = strings.ToUpper(strings.TrimSpace(in.TIN))
	in.BhfID = strings.TrimSpace(in.BhfID)
	in.DeviceSerial = strings.TrimSpace(in.DeviceSerial)
	if in.BhfID == "" {
		in.BhfID = "00"
	}
	fields := map[string]any{}
	if in.Environment != EnvSandbox && in.Environment != EnvProduction {
		fields["environment"] = "sandbox or production"
	}
	if !kraPIN.MatchString(in.TIN) {
		fields["tin"] = "the business KRA PIN (e.g. P051234567X)"
	}
	if !bhfIDRe.MatchString(in.BhfID) {
		fields["bhf_id"] = "the 2-digit KRA branch id (00 for the head office)"
	}
	if !serialRe.MatchString(in.DeviceSerial) {
		fields["device_serial"] = "the device serial number KRA approved (letters, digits, . _ - /)"
	}
	if len(fields) > 0 {
		return Device{}, httpx.ErrValidation.WithDetails(fields)
	}
	if cur, err := s.repo.DeviceByBranch(ctx, tenantID, b.ID); err == nil {
		changed := cur.Environment != in.Environment || cur.TIN != in.TIN || cur.BhfID != in.BhfID ||
			cur.DeviceSerial != in.DeviceSerial
		if changed {
			used, err := s.repo.HasNumberedInvoices(ctx, cur.ID)
			if err != nil {
				return Device{}, err
			}
			if used {
				return Device{}, ErrIdentityFixed
			}
		}
	} else if !isNotFound(err) {
		return Device{}, err
	}
	if err := s.repo.UpsertDevice(ctx, Device{TenantID: tenantID, BranchID: b.ID, Environment: in.Environment,
		TIN: in.TIN, BhfID: in.BhfID, DeviceSerial: in.DeviceSerial}); err != nil {
		return Device{}, err
	}
	d, err := s.repo.DeviceByBranch(ctx, tenantID, b.ID)
	if err != nil {
		return Device{}, err
	}
	if key := strings.TrimSpace(in.CmcKey); key != "" {
		sealed, err := s.seal(key)
		if err != nil {
			return Device{}, err
		}
		if err := s.repo.SetInitialized(ctx, d.ID, sealed, strings.TrimSpace(in.CUID), d.MrcNo,
			d.TaxpayerName, d.KRABranchName); err != nil {
			return Device{}, err
		}
		return s.repo.DeviceByID(ctx, d.ID)
	}
	return d, nil
}

// initInfo is the device initialisation answer (KRA nests it under "info").
type initInfo struct {
	TIN      string `json:"tin"`
	TaxprNm  string `json:"taxprNm"`
	BhfID    string `json:"bhfId"`
	BhfNm    string `json:"bhfNm"`
	DvcID    string `json:"dvcId"`
	SdcID    string `json:"sdcId"`
	SdicID   string `json:"sdicId"` // the specification's spelling
	MrcNo    string `json:"mrcNo"`
	CmcKey   string `json:"cmcKey"`
	LastSale any    `json:"lastSaleInvcNo"`
}

// Initialize registers the device with KRA (selectInitOsdcInfo) and keeps
// the communication key it returns, encrypted.
func (s *Service) Initialize(ctx context.Context, tenantID uint64, branchPub string) (Device, error) {
	d, err := s.deviceFor(ctx, tenantID, branchPub)
	if err != nil {
		return Device{}, err
	}
	var data struct {
		Info *initInfo `json:"info"`
		initInfo
	}
	_, _, cerr := s.client(d).Call(ctx, "selectInitOsdcInfo", Auth{TIN: d.TIN, BhfID: d.BhfID},
		map[string]any{"dvcSrlNo": d.DeviceSerial}, &data)
	info := data.initInfo
	if data.Info != nil {
		info = *data.Info
	}
	if cerr != nil {
		var ke *Error
		if errors.As(cerr, &ke) && ke.Code == ResultInstalled && info.CmcKey == "" {
			msg := "KRA says this device is already initialised but did not return its communication key. " +
				"Enter the cmcKey from the first initialisation, or ask KRA (timsupport@kra.go.ke) to reset the device."
			_ = s.repo.SetDeviceHealth(ctx, d.ID, DeviceError, msg)
			return Device{}, httpx.NewError(409, "etims_already_installed", msg)
		}
		if info.CmcKey == "" {
			_ = s.repo.SetDeviceHealth(ctx, d.ID, DeviceError, cerr.Error())
			return Device{}, httpx.NewError(502, "etims_init_failed", "KRA did not initialise the device: "+cerr.Error())
		}
	}
	if info.CmcKey == "" {
		return Device{}, httpx.NewError(502, "etims_init_failed", "KRA's answer had no communication key.")
	}
	sealed, err := s.seal(info.CmcKey)
	if err != nil {
		return Device{}, err
	}
	cuID := firstNonEmpty(info.SdcID, info.SdicID)
	if err := s.repo.SetInitialized(ctx, d.ID, sealed, cuID, info.MrcNo, info.TaxprNm, info.BhfNm); err != nil {
		return Device{}, err
	}
	return s.repo.DeviceByID(ctx, d.ID)
}

// SyncCodes downloads KRA's code lists and item classifications.
func (s *Service) SyncCodes(ctx context.Context, tenantID uint64, branchPub string) (int, int, error) {
	d, err := s.deviceFor(ctx, tenantID, branchPub)
	if err != nil {
		return 0, 0, err
	}
	a, err := s.auth(d)
	if err != nil {
		return 0, 0, err
	}
	c := s.client(d)
	var codes struct {
		ClsList []struct {
			CdCls   string `json:"cdCls"`
			UseYn   string `json:"useYn"`
			DtlList []struct {
				Cd     string `json:"cd"`
				CdNm   string `json:"cdNm"`
				SrtOrd int    `json:"srtOrd"`
				UseYn  string `json:"useYn"`
			} `json:"dtlList"`
		} `json:"clsList"`
	}
	if _, _, err := c.Call(ctx, "selectCodeList", a, map[string]any{"lastReqDt": "20180101000000"}, &codes); err != nil {
		_ = s.repo.SetDeviceHealth(ctx, d.ID, deviceStatusFor(err), err.Error())
		return 0, 0, httpx.NewError(502, "etims_codes_failed", "KRA code lists: "+err.Error())
	}
	nCodes := 0
	for _, cls := range codes.ClsList {
		for _, dt := range cls.DtlList {
			if dt.Cd == "" {
				continue
			}
			if err := s.repo.UpsertCode(ctx, cls.CdCls, dt.Cd, dt.CdNm, dt.SrtOrd, dt.UseYn != "N"); err != nil {
				return nCodes, 0, err
			}
			nCodes++
		}
	}
	var classes struct {
		ItemClsList []struct {
			ItemClsCd  string  `json:"itemClsCd"`
			ItemClsNm  string  `json:"itemClsNm"`
			ItemClsLvl int     `json:"itemClsLvl"`
			TaxTyCd    *string `json:"taxTyCd"`
			UseYn      string  `json:"useYn"`
		} `json:"itemClsList"`
	}
	if _, _, err := c.Call(ctx, "selectItemClsList", a, map[string]any{"lastReqDt": "20180101000000"}, &classes); err != nil {
		_ = s.repo.SetDeviceHealth(ctx, d.ID, deviceStatusFor(err), err.Error())
		return nCodes, 0, httpx.NewError(502, "etims_codes_failed", "KRA item classifications: "+err.Error())
	}
	nCls := 0
	for _, ic := range classes.ItemClsList {
		if ic.ItemClsCd == "" {
			continue
		}
		var tc *string
		if ic.TaxTyCd != nil && taxcalc.Valid(*ic.TaxTyCd) {
			tc = ic.TaxTyCd
		}
		if err := s.repo.UpsertItemClass(ctx, ItemClass{Code: ic.ItemClsCd, Name: ic.ItemClsNm,
			Level: ic.ItemClsLvl, TaxCode: tc}, ic.UseYn != "N"); err != nil {
			return nCodes, nCls, err
		}
		nCls++
	}
	_ = s.repo.SetCodesSynced(ctx, d.ID)
	_ = s.repo.SetDeviceHealth(ctx, d.ID, "", "")
	return nCodes, nCls, nil
}

// SetEnabled switches invoice submission on or off for a branch.
func (s *Service) SetEnabled(ctx context.Context, tenantID uint64, branchPub string, on bool) (Device, error) {
	d, err := s.deviceFor(ctx, tenantID, branchPub)
	if err != nil {
		return Device{}, err
	}
	if on && (d.Status != DeviceActive || len(d.CmcKey) == 0) {
		return Device{}, ErrNotActive
	}
	if err := s.repo.SetEnabled(ctx, d.ID, on); err != nil {
		return Device{}, err
	}
	return s.repo.DeviceByID(ctx, d.ID)
}

func (s *Service) deviceFor(ctx context.Context, tenantID uint64, branchPub string) (Device, error) {
	b, err := s.repo.BranchByPublicID(ctx, tenantID, branchPub)
	if err != nil {
		return Device{}, httpx.ErrNotFound
	}
	d, err := s.repo.DeviceByBranch(ctx, tenantID, b.ID)
	if isNotFound(err) {
		return Device{}, ErrNoDevice
	}
	return d, err
}

func deviceStatusFor(err error) string {
	if KindOf(err) == DeviceProblem {
		return DeviceError
	}
	return ""
}

// ---- queue processing ----------------------------------------------------------

// lockName serialises one device's submissions across API and worker
// processes: invoice numbers must reach KRA in order with no gaps.
func lockName(deviceID uint64) string { return "mauzo.etims." + strconv.FormatUint(deviceID, 10) }

// withDeviceLock runs fn holding the device's named lock (waiting up to
// wait). It reports false when the lock was busy.
func (s *Service) withDeviceLock(ctx context.Context, deviceID uint64, wait time.Duration, fn func() error) (bool, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	secs := int(math.Ceil(wait.Seconds()))
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, ?)`, lockName(deviceID), secs).Scan(&got); err != nil {
		return false, err
	}
	if !got.Valid || got.Int64 != 1 {
		return false, nil
	}
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `SELECT RELEASE_LOCK(?)`, lockName(deviceID))
	}()
	return true, fn()
}

// Sweep creates the invoices every enabled device owes and sends them.
// The worker calls it on a timer; it is safe to run anywhere, any time.
func (s *Service) Sweep(ctx context.Context) error {
	devices, err := s.repo.EnabledDevices(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range devices {
		if err := s.repo.Sweep(ctx, d); err != nil {
			errs = append(errs, fmt.Errorf("device %d sweep: %w", d.ID, err))
			continue
		}
		if _, err := s.withDeviceLock(ctx, d.ID, 0, func() error {
			_, perr := s.process(ctx, d.ID, time.Time{}, 0)
			return perr
		}); err != nil {
			errs = append(errs, fmt.Errorf("device %d: %w", d.ID, err))
		}
	}
	return errors.Join(errs...)
}

// SubmitSale sends a just-completed sale to KRA and waits up to wait for
// the signature, so the receipt can carry it. Anything that does not finish
// in time stays queued for the worker. Never fails the (committed) sale.
func (s *Service) SubmitSale(ctx context.Context, tenantID, branchID, saleID uint64, wait time.Duration) {
	// The till may stop waiting; the exchange with KRA must still finish.
	ctx = context.WithoutCancel(ctx)
	d, err := s.repo.DeviceByBranch(ctx, tenantID, branchID)
	if err != nil || !d.canSend() {
		return // the sweep picks the sale up once the device can send
	}
	if err := s.repo.EnqueueSale(ctx, d, saleID); err != nil {
		s.log.Warn("etims: enqueue sale", "sale", saleID, "err", err)
		return
	}
	if wait <= 0 || d.Status != DeviceActive {
		return // a device in error is retried by the worker, not at the till
	}
	until := s.now().Add(wait)
	if _, err := s.withDeviceLock(ctx, d.ID, wait, func() error {
		_, perr := s.process(ctx, d.ID, until, saleID)
		return perr
	}); err != nil {
		s.log.Warn("etims: submit sale", "sale", saleID, "err", err)
	}
}

// maxPerPass bounds one processing pass.
const maxPerPass = 200

// process sends a device's queue in order. Caller holds the device lock.
// until (zero = no limit) stops picking new invoices; target, when set,
// stops as soon as that sale's invoice is settled. It reports whether the
// target got signed.
func (s *Service) process(ctx context.Context, deviceID uint64, until time.Time, target uint64) (bool, error) {
	d, err := s.repo.DeviceByID(ctx, deviceID)
	if err != nil {
		return false, err
	}
	if !d.canSend() {
		return false, nil
	}
	a, err := s.auth(d)
	if err != nil {
		return false, err
	}
	rates := map[string]decimal.Decimal{}
	if s.rates != nil {
		if rates, err = s.rates.RatesAt(ctx, s.now()); err != nil {
			return false, err
		}
	}
	queue, err := s.repo.Queue(ctx, deviceID, maxPerPass)
	if err != nil {
		return false, err
	}
	for _, inv := range queue {
		if !until.IsZero() && s.now().After(until) {
			return false, nil
		}
		if inv.NextAttemptAt.After(s.now()) {
			if inv.InvcNo != nil {
				// This invoice holds a number KRA may already have: nothing
				// after it may be numbered until it is settled.
				return false, nil
			}
			continue
		}
		stop, err := s.send(ctx, &d, a, inv, rates)
		if err != nil {
			return false, err
		}
		if target != 0 && inv.SourceType == SourceSale && inv.SourceID == target {
			cur, _ := s.repo.InvoiceBySource(ctx, inv.TenantID, SourceSale, target)
			return cur.Status == StatusSigned, nil
		}
		if stop {
			return false, nil
		}
	}
	return false, nil
}

// localError is a problem with our own data (the invoice cannot be built).
type localError struct{ msg string }

func (e *localError) Error() string { return e.msg }

// send transmits one invoice. stop=true when the device must pause (the
// outcome is unknown, or the device itself was refused).
func (s *Service) send(ctx context.Context, d *Device, a Auth, inv Invoice, rates map[string]decimal.Decimal) (bool, error) {
	for range 20 { // bounded: a 994 on a first send advances the number and tries again
		body, berr := s.buildInvoice(ctx, *d, a, inv, rates)
		if berr != nil {
			return s.buildFailed(ctx, d, inv, berr)
		}
		no, err := s.numberFor(ctx, d, &inv)
		if err != nil {
			return true, err
		}
		body["invcNo"] = no
		var data signedData
		env, reqRaw, cerr := s.client(*d).Call(ctx, "saveTrnsSalesOsdc", a, body, &data)
		respRaw, _ := json.Marshal(env)
		ex := exchange{no: no, code: env.ResultCd, err: cerr, req: string(reqRaw), resp: string(respRaw)}
		stop, again, err := s.settle(ctx, d, &inv, ex, data)
		if !again {
			return stop, err
		}
	}
	return true, s.repo.MarkRetry(ctx, inv.ID, s.now().Add(time.Minute), "", "invoice number kept colliding at KRA", "", "")
}

// signedData is the payload of an accepted saveTrnsSalesOsdc.
type signedData struct {
	CurRcptNo   json.Number `json:"curRcptNo"`
	TotRcptNo   json.Number `json:"totRcptNo"`
	IntrlData   string      `json:"intrlData"`
	RcptSign    string      `json:"rcptSign"`
	SdcDateTime string      `json:"sdcDateTime"`
}

// exchange is one saveTrnsSalesOsdc round trip.
type exchange struct {
	no        uint64
	code      string
	err       error
	req, resp string
}

// buildFailed settles an invoice whose body could not be built.
func (s *Service) buildFailed(ctx context.Context, d *Device, inv Invoice, berr error) (bool, error) {
	var le *localError
	if errors.As(berr, &le) {
		if le.msg == waitOriginal {
			return false, nil // credit note waits for its original sale; others may go
		}
		return false, s.repo.MarkFailed(ctx, inv.ID, StatusRejected, "", le.msg, "", "", true)
	}
	switch KindOf(berr) {
	case Unknown, DeviceProblem:
		return true, s.retryLater(ctx, d, inv, berr, "", "")
	case Rejected:
		return false, s.repo.MarkFailed(ctx, inv.ID, StatusRejected, codeOf(berr), berr.Error(), "", "", true)
	default:
		return false, berr
	}
}

// numberFor returns the invoice's number, allocating the next one on its
// first send. A number once sent is kept until KRA settles it.
func (s *Service) numberFor(ctx context.Context, d *Device, inv *Invoice) (uint64, error) {
	if inv.InvcNo != nil {
		return *inv.InvcNo, nil
	}
	no := d.LastInvoiceNo + 1
	if err := s.repo.AssignNumber(ctx, inv.ID, no); err != nil {
		return 0, err
	}
	inv.InvcNo = &no
	return no, nil
}

// settle records KRA's answer. again=true asks send to retry at once with a
// fresh number (our counter was behind KRA's).
func (s *Service) settle(ctx context.Context, d *Device, inv *Invoice, ex exchange, data signedData) (stop, again bool, err error) {
	no, cerr := ex.no, ex.err
	switch KindOf(cerr) {
	case Accepted:
		if data.RcptSign == "" {
			// Accepted without a signature: treat like a lost answer.
			return true, false, s.retryLater(ctx, d, *inv,
				&Error{Kind: Unknown, Msg: "KRA accepted the invoice without a signature"}, ex.req, ex.resp)
		}
		rc, _ := strconv.ParseUint(data.CurRcptNo.String(), 10, 64)
		tot, _ := strconv.ParseUint(data.TotRcptNo.String(), 10, 64)
		if err := s.repo.MarkSigned(ctx, inv.ID, Signed{RcptNo: rc, TotRcptNo: tot, IntrlData: data.IntrlData,
			RcptSign: data.RcptSign, SdcDT: data.SdcDateTime, CUID: d.CUID, ResultCd: ex.code,
			Request: ex.req, Resp: ex.resp}); err != nil {
			return true, false, err
		}
		d.LastInvoiceNo = max(d.LastInvoiceNo, no)
		_ = s.repo.AdvanceInvoiceNo(ctx, d.ID, no)
		_ = s.repo.SetDeviceHealth(ctx, d.ID, "", "")
		return false, false, nil
	case Duplicate:
		_ = s.repo.AdvanceInvoiceNo(ctx, d.ID, no)
		d.LastInvoiceNo = max(d.LastInvoiceNo, no)
		if inv.Attempts > 0 {
			// We sent this number before and lost the answer: KRA has it.
			return false, false, s.repo.MarkFailed(ctx, inv.ID, StatusReview, ex.code,
				fmt.Sprintf("KRA already holds invoice %d: an earlier send went through but its signature was lost. "+
					"Check it on the eTIMS portal.", no), ex.req, ex.resp, false)
		}
		// Our counter was behind KRA's: skip that number and try the next.
		s.log.Warn("etims: invoice number already used at KRA; advancing", "device", d.ID, "invc_no", no)
		if err := s.repo.ReleaseNumber(ctx, inv.ID); err != nil {
			return true, false, err
		}
		inv.InvcNo = nil
		return false, true, nil
	case DeviceProblem:
		_ = s.repo.SetDeviceHealth(ctx, d.ID, DeviceError, cerr.Error())
		if inv.Attempts == 0 {
			_ = s.repo.ReleaseNumber(ctx, inv.ID) // KRA refused the device, not this number
		}
		return true, false, s.repo.MarkRetry(ctx, inv.ID, s.now().Add(10*time.Minute), codeOf(cerr), cerr.Error(), ex.req, ex.resp)
	case Rejected:
		// KRA refused the data; the number was not used. (Had an earlier send
		// of this number reached KRA, the resend would have been answered 994.)
		return false, false, s.repo.MarkFailed(ctx, inv.ID, StatusRejected, codeOf(cerr), cerr.Error(), ex.req, ex.resp, true)
	default: // Unknown: keep the number and send the same invoice again later
		return true, false, s.retryLater(ctx, d, *inv, cerr, ex.req, ex.resp)
	}
}

// retryLater schedules a resend with backoff (30 s doubling to 30 min).
func (s *Service) retryLater(ctx context.Context, d *Device, inv Invoice, cause error, req, resp string) error {
	delay := 30 * time.Second << min(inv.Attempts, 6)
	if delay > 30*time.Minute {
		delay = 30 * time.Minute
	}
	delay += time.Duration(mrand.Int64N(int64(delay / 5))) //nolint:gosec // jitter, not security
	_ = s.repo.SetDeviceHealth(ctx, d.ID, deviceStatusFor(cause), cause.Error())
	return s.repo.MarkRetry(ctx, inv.ID, s.now().Add(delay), codeOf(cause), cause.Error(), req, resp)
}

func codeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

const waitOriginal = "waiting for the original sale invoice"

// buildInvoice assembles the request for one invoice (registering any item
// KRA does not know yet).
func (s *Service) buildInvoice(ctx context.Context, d Device, a Auth, inv Invoice, rates map[string]decimal.Decimal) (map[string]any, error) {
	head, err := s.repo.Sale(ctx, inv.TenantID, inv.SaleID)
	if err != nil {
		return nil, err
	}
	pays, err := s.repo.PaymentTotals(ctx, inv.SaleID)
	if err != nil {
		return nil, err
	}
	custTIN := firstNonEmpty(head.BuyerPIN)
	if custTIN == "" && kraPIN.MatchString(strings.ToUpper(strings.TrimSpace(head.CustomerPIN))) {
		custTIN = strings.ToUpper(strings.TrimSpace(head.CustomerPIN))
	}
	h := docHead{
		trdInvcNo: inv.TrdInvcNo, receiptType: inv.ReceiptType, when: head.SoldAt, saleDay: head.SoldAt,
		custTIN: custTIN, custName: firstNonEmpty(head.BuyerName, head.CustomerName),
		payment: PaymentType(pays), userID: head.CashierID, userName: head.CashierName,
		tradeName: head.BusinessName, address: head.Address,
	}
	var src []SaleLine
	var amounts, qtys []decimal.Decimal
	switch inv.SourceType {
	case SourceSale:
		if src, err = s.repo.SaleLines(ctx, inv.SaleID); err != nil {
			return nil, err
		}
		for _, l := range src {
			amounts, qtys = append(amounts, l.Total), append(qtys, l.Qty)
		}
	case SourceReturn, SourceVoid:
		if src, amounts, qtys, err = s.creditLines(ctx, inv, head, &h); err != nil {
			return nil, err
		}
	default:
		return nil, &localError{msg: "unknown document type " + inv.SourceType}
	}
	items, err := s.ensureItems(ctx, d, a, src)
	if err != nil {
		return nil, err
	}
	lines := make([]docLine, 0, len(src))
	for i, l := range src {
		attrs := attrsOf(l)
		lines = append(lines, docLine{
			item: items[i], name: l.Name, barcode: attrs.barcode, pkgUnit: attrs.pkgUnit, qtyUnit: attrs.qtyUnit,
			qty: qtys[i], unitPrice: l.UnitPrice, amount: amounts[i], code: lineCode(l), rate: lineRate(l, rates),
		})
	}
	body, total, err := buildDocument(d, h, lines, rates)
	if err != nil {
		return nil, &localError{msg: err.Error()}
	}
	if inv.SourceType == SourceSale && !total.Equal(taxcalc.Round(head.Total)) {
		return nil, &localError{msg: fmt.Sprintf("the invoice lines total %s but the sale total is %s",
			total.StringFixed(2), head.Total.StringFixed(2))}
	}
	return body, nil
}

// creditLines loads a credit note's lines (refund or void) and points it
// at the original sale invoice, which must be settled at KRA first.
func (s *Service) creditLines(ctx context.Context, inv Invoice, head SaleHead, h *docHead) (
	src []SaleLine, amounts, qtys []decimal.Decimal, err error) {
	org, err := s.repo.InvoiceBySource(ctx, inv.TenantID, SourceSale, inv.SaleID)
	if err != nil {
		return nil, nil, nil, &localError{msg: "the original sale has no eTIMS invoice"}
	}
	switch org.Status {
	case StatusSigned, StatusReview:
		if org.InvcNo == nil {
			return nil, nil, nil, &localError{msg: "the original sale invoice has no KRA number"}
		}
		h.orgInvcNo = *org.InvcNo
		_ = s.repo.SetOrigin(ctx, inv.ID, h.orgInvcNo)
	case StatusPending:
		return nil, nil, nil, &localError{msg: waitOriginal}
	default:
		return nil, nil, nil, &localError{msg: "the original sale was not accepted by KRA (" + org.Status +
			"); fix and resend it first"}
	}
	h.refund = true
	if inv.SourceType == SourceReturn {
		rt, err := s.repo.Return(ctx, inv.TenantID, inv.SourceID)
		if err != nil {
			return nil, nil, nil, err
		}
		rl, err := s.repo.ReturnLines(ctx, rt.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, l := range rl {
			src = append(src, l.SaleLine)
			amounts, qtys = append(amounts, l.ReturnAmount), append(qtys, l.ReturnQty)
		}
		h.when = rt.CreatedAt
		h.userID, h.userName = firstNonEmpty(rt.CreatorID, h.userID), firstNonEmpty(rt.CreatorName, h.userName)
	} else {
		if src, err = s.repo.SaleLines(ctx, inv.SaleID); err != nil {
			return nil, nil, nil, err
		}
		for _, l := range src {
			amounts, qtys = append(amounts, l.Total), append(qtys, l.Qty)
		}
		if head.VoidedAt != nil {
			h.when = *head.VoidedAt
		}
	}
	h.saleDay = h.when
	return src, amounts, qtys, nil
}

// ensureItems registers every product of a document with the device
// (saveItem) unless KRA already has it as it is now.
func (s *Service) ensureItems(ctx context.Context, d Device, a Auth, lines []SaleLine) ([]Item, error) {
	out := make([]Item, len(lines))
	done := map[[2]uint64]Item{}
	var missing []string
	for i, l := range lines {
		vk := uint64(0)
		if l.VariantID != nil {
			vk = *l.VariantID
		}
		key := [2]uint64{l.ProductID, vk}
		if it, ok := done[key]; ok {
			out[i] = it
			continue
		}
		attrs := attrsOf(l)
		if attrs.class == "" {
			missing = append(missing, l.Name)
			continue
		}
		fp := attrs.fingerprint()
		cur, err := s.repo.ItemFor(ctx, d.ID, l.ProductID, vk)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		if err == nil && cur.RegisteredAt != nil && cur.Fingerprint == fp {
			done[key], out[i] = cur, cur
			continue
		}
		it := cur
		if it.ItemCd == "" {
			seq, err := s.repo.NextItemSeq(ctx, d.ID)
			if err != nil {
				return nil, err
			}
			it = Item{DeviceID: d.ID, ProductID: l.ProductID, VariantKey: vk,
				ItemCd: ItemCode(attrs.origin, attrs.itemType, attrs.pkgUnit, attrs.qtyUnit, seq)}
		}
		it.ItemClsCd, it.TaxCode, it.Name, it.Fingerprint = attrs.class, attrs.taxCode, attrs.name, fp
		_, _, cerr := s.client(d).Call(ctx, "saveItem", a, itemBody(it, attrs), nil)
		switch KindOf(cerr) {
		case Accepted, Duplicate: // 994: KRA already has this code (an earlier lost answer)
			if err := s.repo.SaveItem(ctx, d.TenantID, it, true, ""); err != nil {
				return nil, err
			}
		case Rejected:
			_ = s.repo.SaveItem(ctx, d.TenantID, it, false, cerr.Error())
			return nil, &localError{msg: fmt.Sprintf("KRA refused item %q: %s", l.Name, cerr.Error())}
		default:
			_ = s.repo.SaveItem(ctx, d.TenantID, it, false, cerr.Error())
			return nil, cerr
		}
		done[key], out[i] = it, it
	}
	if len(missing) > 0 {
		return nil, &localError{msg: "set the KRA item classification for: " + strings.Join(dedupe(missing), ", ")}
	}
	return out, nil
}

func dedupe(v []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range v {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---- reading -------------------------------------------------------------------

// Fiscal returns a sale's fiscal data for its receipt: nil when the branch
// does not use eTIMS, Pending until KRA signs it.
func (s *Service) Fiscal(ctx context.Context, tenantID, branchID, saleID uint64) (*Fiscal, error) {
	inv, err := s.repo.InvoiceBySource(ctx, tenantID, SourceSale, saleID)
	if isNotFound(err) {
		d, derr := s.repo.DeviceByBranch(ctx, tenantID, branchID)
		if derr != nil || !d.Enabled {
			return nil, nil //nolint:nilnil // no eTIMS for this branch
		}
		return &Fiscal{Pending: true}, nil
	}
	if err != nil {
		return nil, err
	}
	if inv.Status == StatusCancelled {
		return nil, nil //nolint:nilnil // never fiscalised
	}
	d, err := s.repo.DeviceByID(ctx, inv.DeviceID)
	if err != nil {
		return nil, err
	}
	if inv.Status != StatusSigned {
		return &Fiscal{Pending: true}, nil
	}
	f := &Fiscal{Environment: d.Environment, TIN: d.TIN, BhfID: d.BhfID, CUID: firstNonEmpty(inv.CUID, d.CUID),
		Internal: Dashed(inv.IntrlData), Signature: Dashed(inv.RcptSign),
		QRURL: VerifyURL(d.Environment, d.TIN, d.BhfID, inv.RcptSign)}
	if inv.RcptNo != nil {
		f.InvoiceNo = f.CUID + "/" + strconv.FormatUint(*inv.RcptNo, 10)
		if inv.TotRcptNo != nil {
			f.Counter = strconv.FormatUint(*inv.RcptNo, 10) + "/" + strconv.FormatUint(*inv.TotRcptNo, 10) + " NS"
		}
	}
	if t, err := time.ParseInLocation("20060102150405", inv.SdcDateTime, nairobi); err == nil {
		f.SignedAt = t
	} else if inv.SignedAt != nil {
		f.SignedAt = *inv.SignedAt
	}
	return f, nil
}

// Retry puts a refused invoice back in the queue.
func (s *Service) Retry(ctx context.Context, tenantID, id uint64) error {
	ok, err := s.repo.Requeue(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NewError(409, "etims_not_retryable", "Only a rejected or review invoice can be sent again.")
	}
	return nil
}

// ReceiptFiscal is Fiscal in receipt form (receipts.FiscalSource).
func (s *Service) ReceiptFiscal(ctx context.Context, tenantID, branchID, saleID uint64) (*receiptfmt.Fiscal, error) {
	f, err := s.Fiscal(ctx, tenantID, branchID, saleID)
	if err != nil || f == nil {
		return nil, err
	}
	if f.Pending {
		return &receiptfmt.Fiscal{Pending: true}, nil
	}
	return &receiptfmt.Fiscal{
		InvoiceNo: f.InvoiceNo, CUSerial: f.CUID, Counter: f.Counter, Signature: f.Signature,
		Internal: f.Internal, QRData: f.QRURL, SignedAt: f.SignedAt.In(nairobi).Format("02/01/2006 15:04:05"),
	}, nil
}
