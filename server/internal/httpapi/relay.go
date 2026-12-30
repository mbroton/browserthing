package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"server/internal/db/data"
	"server/internal/relay"
	"server/internal/scheduler"
)

type relayHandler struct {
	pool           *pgxpool.Pool
	queries        *data.Queries
	authenticator  Authenticator
	scheduler      *scheduler.Scheduler
	manager        *relay.Manager
	defaultBrowser string
	dialTimeout    time.Duration
	netDial        func(ctx context.Context, network, address string) (net.Conn, error)
	logger         *slog.Logger
	upgrader       websocket.Upgrader
}

const relayTransitionTimeout = 5 * time.Second
const nodeMaxHeaderBytes = 16 << 10

type handshakeRejection struct {
	status  int
	message string
}

func (e *handshakeRejection) Error() string { return e.message }
func (e *handshakeRejection) Unwrap() error { return websocket.ErrBadHandshake }

var errHeadersTooLarge = &handshakeRejection{http.StatusRequestHeaderFieldsTooLarge, "WebSocket request headers too large"}

var sameWorkerRetryDelays = []time.Duration{
	100 * time.Millisecond,
	200 * time.Millisecond,
	400 * time.Millisecond,
	800 * time.Millisecond,
}

func registerRelayRoutes(
	mux *http.ServeMux,
	pool *pgxpool.Pool,
	queries *data.Queries,
	authenticator Authenticator,
	sessionScheduler *scheduler.Scheduler,
	manager *relay.Manager,
	defaultBrowser string,
	dialTimeout time.Duration,
	logger *slog.Logger,
) {
	handler := &relayHandler{
		pool:           pool,
		queries:        queries,
		authenticator:  authenticator,
		scheduler:      sessionScheduler,
		manager:        manager,
		defaultBrowser: defaultBrowser,
		dialTimeout:    dialTimeout,
		logger:         logger,
		upgrader:       websocket.Upgrader{HandshakeTimeout: relayTransitionTimeout},
	}
	mux.HandleFunc("GET /{$}", handler.implicit)
	mux.HandleFunc("GET /sessions/{id}", handler.explicit)
}

func (h *relayHandler) implicit(w http.ResponseWriter, request *http.Request) {
	browser := h.defaultBrowser
	if requested := request.URL.Query().Get("browser"); requested != "" {
		if !validBrowser(requested) {
			writeRelayError(
				w,
				http.StatusBadRequest,
				fmt.Sprintf("Unknown browser type: %s - allowed: chromium, firefox, webkit", requested),
			)
			return
		}
		browser = requested
	}
	pool, err := scheduler.ParsePool(request.URL.Query().Get("pool"))
	if err != nil {
		writeRelayError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.preflight(w, request) {
		return
	}
	principal, ok := authenticateRelay(w, request, h.authenticator, h.logger)
	if !ok {
		return
	}
	if h.scheduler == nil {
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	_, versionPrefix, _ := relay.UserAgentVersion(request.UserAgent())
	session, err := h.scheduler.Admit(request.Context(), scheduler.ClaimRequest{
		Pool:            pool,
		Browser:         browser,
		VersionPrefix:   versionPrefix,
		CreatedByKey:    principal.KeyID,
		ConnectMetadata: json.RawMessage(`{}`),
	})
	if err != nil {
		h.writeAdmissionError(w, err)
		return
	}
	h.attach(w, request, session)
}

func (h *relayHandler) explicit(w http.ResponseWriter, request *http.Request) {
	if !h.preflight(w, request) {
		return
	}
	if _, ok := authenticateRelay(w, request, h.authenticator, h.logger); !ok {
		return
	}
	sessionID, err := uuid.Parse(request.PathValue("id"))
	if err != nil {
		writeRelayError(w, http.StatusNotFound, "session not found")
		return
	}
	session, err := h.queries.GetSession(request.Context(), sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeRelayError(w, http.StatusNotFound, "session not found")
		return
	}
	if err != nil {
		h.logger.Error("load relay session", "session_id", sessionID, "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	switch session.Status {
	case data.SessionStatusPending:
	case data.SessionStatusRunning:
		if session.TerminationRequested.Bool {
			writeRelayError(w, http.StatusGone, "session is no longer available")
			return
		}
		writeRelayError(w, http.StatusConflict, "session already has an attached client")
		return
	default:
		writeRelayError(w, http.StatusGone, "session is no longer available")
		return
	}
	if clientVersion, clientPrefix, ok := relay.UserAgentVersion(request.UserAgent()); ok {
		sessionPrefix, _ := relay.VersionPrefix(session.PlaywrightVersion)
		if clientPrefix != sessionPrefix {
			writeRelayError(
				w,
				http.StatusConflict,
				fmt.Sprintf(
					"client Playwright version %s is incompatible with session version %s",
					clientVersion,
					session.PlaywrightVersion,
				),
			)
			return
		}
	}
	h.attach(w, request, session)
}

func (h *relayHandler) preflight(w http.ResponseWriter, request *http.Request) bool {
	if !websocket.IsWebSocketUpgrade(request) {
		writeRelayError(w, http.StatusUpgradeRequired, "This endpoint is for WebSocket connections only.")
		return false
	}
	if !sameOrigin(request) {
		writeRelayError(w, http.StatusForbidden, "websocket origin is not allowed")
		return false
	}
	if !h.manager.Accepting() {
		w.Header().Set("Retry-After", "1")
		writeRelayError(w, http.StatusServiceUnavailable, "server is shutting down")
		return false
	}
	return true
}

func (h *relayHandler) attach(w http.ResponseWriter, request *http.Request, session data.Session) {
	reservation, err := h.manager.BeginAttach(session.ID)
	if errors.Is(err, relay.ErrDraining) {
		w.Header().Set("Retry-After", "1")
		writeRelayError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	if err != nil {
		h.logger.Error("reserve relay attachment", "session_id", session.ID, "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	defer reservation.Release()

	if _, err := h.queries.StartSession(request.Context(), session.ID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			h.writeRejectedStart(w, request, session.ID)
			return
		}
		h.logger.Error("start relay session", "session_id", session.ID, "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	worker, err := h.dialWorkerWithRetry(request, session)
	if err != nil {
		h.failSession(session.ID)
		if rejection, ok := errors.AsType[*handshakeRejection](err); ok {
			h.logger.Warn("rejected handshake", "session_id", session.ID, "handshake_status", rejection.status, "error", err)
			writeRelayError(w, rejection.status, rejection.message)
			return
		}
		h.logger.Warn("dial session worker", "session_id", session.ID, "error", err)
		writeRelayError(w, http.StatusBadGateway, "worker connection failed")
		return
	}

	client, ok := h.upgradeLiveSession(w, request, session.ID, worker)
	if !ok {
		return
	}
	if err := h.manager.Run(reservation, client, worker); err != nil &&
		!errors.Is(err, relay.ErrDraining) &&
		!errors.Is(err, relay.ErrDuplicateRelay) {
		h.logger.Error("run relay", "session_id", session.ID, "error", err)
	}
}

// upgradeLiveSession holds a row lock on the session across the WebSocket
// upgrade so a concurrent DELETE either commits before the upgrade (causing
// this attach to return 410 without upgrading) or waits until the upgrade has
// completed before marking the session for termination.
func (h *relayHandler) upgradeLiveSession(
	w http.ResponseWriter,
	request *http.Request,
	sessionID uuid.UUID,
	worker *websocket.Conn,
) (*websocket.Conn, bool) {
	tx, err := h.pool.Begin(request.Context())
	if err != nil {
		h.closeWorker(sessionID, worker, websocket.CloseInternalServerErr, "session check failed")
		h.failSession(sessionID)
		h.logger.Error("begin relay upgrade check", "session_id", sessionID, "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return nil, false
	}
	defer func() {
		if rollbackErr := tx.Rollback(context.Background()); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			h.logger.Debug("rollback relay upgrade check", "session_id", sessionID, "error", rollbackErr)
		}
	}()

	locked, err := h.queries.WithTx(tx).LockSession(request.Context(), sessionID)
	if err != nil {
		_ = tx.Rollback(context.Background())
		h.closeWorker(sessionID, worker, websocket.CloseInternalServerErr, "session check failed")
		h.failSession(sessionID)
		h.logger.Error("lock relay session before upgrade", "session_id", sessionID, "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
		return nil, false
	}
	if locked.Status != data.SessionStatusRunning || locked.TerminationRequested.Bool {
		_ = tx.Rollback(context.Background())
		h.closeWorker(sessionID, worker, websocket.CloseGoingAway, "session terminated")
		if locked.Status == data.SessionStatusRunning {
			h.completeSession(sessionID)
		}
		writeRelayError(w, http.StatusGone, "session is no longer available")
		return nil, false
	}

	client, err := h.upgrader.Upgrade(w, request, nil)
	if err != nil {
		_ = tx.Rollback(context.Background())
		h.closeWorker(sessionID, worker, websocket.CloseInternalServerErr, "client upgrade failed")
		h.failSession(sessionID)
		h.logger.Warn("upgrade relay client", "session_id", sessionID, "error", err)
		return nil, false
	}

	commitCtx, cancel := context.WithTimeout(context.Background(), relayTransitionTimeout)
	defer cancel()
	if err := tx.Commit(commitCtx); err != nil {
		_ = relay.ClosePeer(client, websocket.CloseInternalServerErr, "session commit failed")
		_ = client.Close()
		h.closeWorker(sessionID, worker, websocket.CloseInternalServerErr, "session commit failed")
		h.failSession(sessionID)
		h.logger.Error("commit relay upgrade check", "session_id", sessionID, "error", err)
		return nil, false
	}
	return client, true
}

func (h *relayHandler) closeWorker(sessionID uuid.UUID, worker *websocket.Conn, code int, reason string) {
	closeErr := relay.ClosePeer(worker, code, reason)
	if connectionErr := worker.Close(); connectionErr != nil {
		closeErr = errors.Join(closeErr, connectionErr)
	}
	if closeErr != nil &&
		!errors.Is(closeErr, websocket.ErrCloseSent) &&
		!errors.Is(closeErr, net.ErrClosed) {
		h.logger.Debug("close worker before relay start", "session_id", sessionID, "error", closeErr)
	}
}

func (h *relayHandler) dialWorkerWithRetry(
	request *http.Request,
	session data.Session,
) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(request.Context(), h.dialTimeout)
	defer cancel()
	excludedWorkerIDs := []uuid.UUID{}
	dialErrors := []error{}
	for attempt := range 2 {
		worker, err := h.dialSameWorker(dialCtx, request, session)
		if err == nil {
			return worker, nil
		}
		dialErrors = append(dialErrors, fmt.Errorf("worker %s: %w", session.WorkerID, err))
		if _, ok := errors.AsType[*handshakeRejection](err); ok {
			break
		}
		excludedWorkerIDs = append(excludedWorkerIDs, session.WorkerID)

		if !isTemporaryDNSError(err) {
			if _, stallErr := h.queries.StallWorker(request.Context(), session.WorkerID); stallErr != nil &&
				!errors.Is(stallErr, pgx.ErrNoRows) {
				dialErrors = append(dialErrors, fmt.Errorf("stalling failed worker: %w", stallErr))
				return nil, errors.Join(dialErrors...)
			}
		}
		if attempt == 1 || h.scheduler == nil {
			break
		}
		session, err = h.scheduler.Reassign(dialCtx, session.ID, excludedWorkerIDs)
		if err != nil {
			dialErrors = append(dialErrors, fmt.Errorf("reassigning session: %w", err))
			return nil, errors.Join(dialErrors...)
		}
	}

	return nil, errors.Join(dialErrors...)
}

// dialSameWorker retries transport failures on the session's worker with a
// short backoff. A worker that answers the handshake with an HTTP error is
// reachable, so its answer is final.
func (h *relayHandler) dialSameWorker(
	ctx context.Context,
	request *http.Request,
	session data.Session,
) (*websocket.Conn, error) {
	for attempt := 0; ; attempt++ {
		worker, err := h.dialWorker(ctx, request, session)
		if err == nil ||
			errors.Is(err, websocket.ErrBadHandshake) ||
			attempt == len(sameWorkerRetryDelays) {
			return worker, err
		}
		delay := sameWorkerRetryDelays[attempt]
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			return nil, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, err
		case <-timer.C:
		}
	}
}

// isTemporaryDNSError reports a resolver failure that says nothing about the
// worker's health, such as a SERVFAIL from the container network's DNS.
func isTemporaryDNSError(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsTemporary
}

func (h *relayHandler) dialWorker(
	ctx context.Context,
	request *http.Request,
	session data.Session,
) (*websocket.Conn, error) {
	headers := make(http.Header)
	forwardedBytes := 0
	if userAgent := request.UserAgent(); userAgent != "" {
		headers.Set("User-Agent", userAgent)
		forwardedBytes += len("User-Agent") + len(userAgent)
	}
	// Playwright changes this header set across client versions. Prefix
	// forwarding is deliberate because the client is authenticated and the
	// worker is trusted infrastructure. Use an allow-list if workers later use
	// client-controlled headers for privileged actions.
	for name, values := range request.Header {
		if !strings.HasPrefix(strings.ToLower(name), "x-playwright-") {
			continue
		}
		for _, value := range values {
			headers.Add(name, value)
			forwardedBytes += len(name) + len(value)
		}
	}
	if forwardedBytes > nodeMaxHeaderBytes {
		return nil, errHeadersTooLarge
	}
	headers.Set("x-pwd-session-id", session.ID.String())
	dialer := websocket.Dialer{HandshakeTimeout: h.dialTimeout, NetDialContext: h.netDial}
	connection, response, err := dialer.DialContext(ctx, session.WorkerAddress, headers)
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	if response != nil && errors.Is(err, websocket.ErrBadHandshake) {
		status := response.StatusCode
		switch status {
		case http.StatusPreconditionRequired:
			return nil, &handshakeRejection{status, "incompatible Playwright version"}
		case http.StatusRequestHeaderFieldsTooLarge:
			return nil, errHeadersTooLarge
		}
		h.logger.Warn("worker handshake failed", "session_id", session.ID, "worker_id", session.WorkerID, "handshake_status", status)
	}
	if err != nil {
		return nil, fmt.Errorf("dialing worker: %w", err)
	}
	return connection, nil
}

func (h *relayHandler) writeRejectedStart(w http.ResponseWriter, request *http.Request, sessionID uuid.UUID) {
	session, err := h.queries.GetSession(request.Context(), sessionID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			h.logger.Error("load rejected relay session", "session_id", sessionID, "error", err)
		}
		writeRelayError(w, http.StatusGone, "session is no longer available")
		return
	}
	if session.Status == data.SessionStatusRunning && !session.TerminationRequested.Bool {
		writeRelayError(w, http.StatusConflict, "session already has an attached client")
		return
	}
	writeRelayError(w, http.StatusGone, "session is no longer available")
}

func (h *relayHandler) completeSession(sessionID uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), relayTransitionTimeout)
	defer cancel()
	if _, err := h.queries.CompleteSession(ctx, sessionID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.logger.Error("complete relay session", "session_id", sessionID, "error", err)
	}
}

func (h *relayHandler) failSession(sessionID uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), relayTransitionTimeout)
	defer cancel()
	if _, err := h.queries.FailSession(ctx, sessionID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.logger.Error("fail relay session", "session_id", sessionID, "error", err)
	}
}

func (h *relayHandler) writeAdmissionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, scheduler.ErrQueueFull):
		writeRelayError(w, http.StatusTooManyRequests, "session capacity and queue are full")
	case errors.Is(err, scheduler.ErrWaitTimeout):
		w.Header().Set("Retry-After", "1")
		writeRelayError(w, http.StatusServiceUnavailable, queueWaitTimeoutMessage(err))
	case errors.Is(err, scheduler.ErrDraining):
		w.Header().Set("Retry-After", "1")
		writeRelayError(w, http.StatusServiceUnavailable, "server is shutting down")
	case errors.Is(err, context.Canceled):
	default:
		h.logger.Error("admit relay session", "error", err)
		writeRelayError(w, http.StatusInternalServerError, "internal server error")
	}
}

func queueWaitTimeoutMessage(err error) string {
	var noMatch *scheduler.NoMatchingWorkerError
	if errors.As(err, &noMatch) {
		return noMatch.Error()
	}
	return "session queue wait timed out"
}

func authenticateRelay(
	w http.ResponseWriter,
	request *http.Request,
	authenticator Authenticator,
	logger *slog.Logger,
) (Principal, bool) {
	authorization := request.Header.Get("Authorization")
	if authorization == "" {
		if token := request.URL.Query().Get("token"); token != "" {
			authorization = "Bearer " + token
		}
	}
	principal, err := authenticator.Authenticate(request.Context(), authorization)
	if errors.Is(err, errUnauthorized) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeRelayError(w, http.StatusUnauthorized, "unauthorized")
		return Principal{}, false
	}
	if err != nil {
		logger.Error("authenticate relay request", "error", err)
		w.Header().Set("Retry-After", "1")
		writeRelayError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return Principal{}, false
	}
	return principal, true
}

func sameOrigin(request *http.Request) bool {
	origins := request.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	if len(origins) != 1 {
		return false
	}
	origin, err := url.Parse(origins[0])
	return err == nil && strings.EqualFold(origin.Host, request.Host)
}

func validBrowser(browser string) bool {
	return browser == "chromium" || browser == "firefox" || browser == "webkit"
}

func writeRelayError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Message string `json:"message"`
	}{Message: message})
}
