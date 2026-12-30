package httpapi

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgconn"

	"server/internal/db/data"
	"server/internal/relay"
	"server/internal/rescuer"
)

func TestRelay_DeleteSlotAndAttachRace(t *testing.T) {
	pool := newMigratedTestPool(t)
	queries := data.New(pool)
	logger := testLogger(io.Discard)

	apiServer := New(
		pool,
		queries,
		NoAuthAuthenticator{},
		logger,
		WithScheduler(newTestSchedulerForRelay(pool, 0)),
	)
	api := httptest.NewServer(apiServer.Handler)
	t.Cleanup(api.Close)

	deleteSession := func(t *testing.T, sessionID string) {
		t.Helper()
		response := requestJSON(t, api.Config.Handler, http.MethodDelete, "/v1/sessions/"+sessionID, nil, "")
		if response.Code != http.StatusNoContent {
			t.Fatalf("DELETE /v1/sessions/%s status = %d, want %d: %s", sessionID, response.Code, http.StatusNoContent, response.Body.String())
		}
	}

	t.Run("deleted running session holds slot across replicas until relay closes", func(t *testing.T) {
		truncateTables(t, pool)
		worker := newEchoWorker(t)
		insertRelayWorker(t, queries, worker.wsURL(), "chromium", "1.62.1", 1)

		manager := newTestRelayManager(queries, logger, relay.Options{HeartbeatInterval: time.Hour})
		relayOwner := New(
			pool,
			queries,
			NoAuthAuthenticator{},
			logger,
			WithRelayManager(manager, "chromium", 5*time.Second),
		)
		relayServer := httptest.NewServer(relayOwner.Handler)
		defer relayServer.Close()

		session := createSession(t, api.URL, "")
		client, _, err := websocket.DefaultDialer.Dial(wsURL(relayServer.URL)+"/sessions/"+session.ID.String(), nil)
		if err != nil {
			t.Fatalf("explicit attach returned an error: %v", err)
		}
		defer client.Close()
		assertMessage(t, client, []byte("worker-ready"))

		deleteSession(t, session.ID.String())

		_, attachResp, attachErr := websocket.DefaultDialer.Dial(wsURL(relayServer.URL)+"/sessions/"+session.ID.String(), nil)
		if attachErr == nil || attachResp == nil || attachResp.StatusCode != http.StatusGone {
			t.Fatalf("attach to terminating session = %v err=%v, want 410", attachResp, attachErr)
		}
		_ = attachResp.Body.Close()

		replacement := requestJSON(t, api.Config.Handler, http.MethodPost, "/v1/sessions", map[string]any{"browser": "chromium"}, "")
		if replacement.Code != http.StatusTooManyRequests {
			t.Fatalf("POST /v1/sessions while deleted relay is still live = %d, want %d: %s", replacement.Code, http.StatusTooManyRequests, replacement.Body.String())
		}

		capResp := requestJSON(t, api.Config.Handler, http.MethodGet, "/v1/capacity", nil, "")
		if capResp.Code != http.StatusOK {
			t.Fatalf("GET /v1/capacity status = %d, want %d", capResp.Code, http.StatusOK)
		}
		var capBody Capacity
		decodeJSON(t, capResp.Body.Bytes(), &capBody)
		if capBody.Totals.ActiveSessions != 1 || capBody.Totals.AvailableSlots != 0 {
			t.Fatalf("capacity while deleted relay is still live = %+v, want active=1 available=0", capBody.Totals)
		}

		if err := client.Close(); err != nil {
			t.Fatalf("closing client socket abruptly: %v", err)
		}
		_ = receiveClose(t, worker, session.ID)
		waitForSession(t, queries, session.ID, func(current data.Session) bool {
			return current.Status == data.SessionStatusCompleted
		})

		pending := createSession(t, api.URL, "")
		deleteSession(t, pending.ID.String())
		storedPending, err := queries.GetSession(t.Context(), pending.ID)
		if err != nil {
			t.Fatalf("GetSession(pending) returned an error: %v", err)
		}
		if storedPending.Status != data.SessionStatusCompleted {
			t.Fatalf("deleted pending session status = %q, want %q", storedPending.Status, data.SessionStatusCompleted)
		}
		reused := createSession(t, api.URL, "")
		deleteSession(t, reused.ID.String())
	})

	t.Run("delete during worker dial prevents client upgrade and holds slot until worker closes", func(t *testing.T) {
		truncateTables(t, pool)
		worker, dialStarted, releaseDial := newGatedEchoWorker(t)
		insertRelayWorker(t, queries, worker.wsURL(), "chromium", "1.62.1", 1)

		manager := newTestRelayManager(queries, logger, relay.Options{HeartbeatInterval: time.Hour})
		relayOwner := New(
			pool,
			queries,
			NoAuthAuthenticator{},
			logger,
			WithRelayManager(manager, "chromium", 5*time.Second),
		)
		relayServer := httptest.NewServer(relayOwner.Handler)
		defer relayServer.Close()
		defer releaseDial()

		session := createSession(t, api.URL, "")

		type dialResult struct {
			client   *websocket.Conn
			response *http.Response
			err      error
		}
		resultCh := make(chan dialResult, 1)
		go func() {
			client, response, err := websocket.DefaultDialer.Dial(wsURL(relayServer.URL)+"/sessions/"+session.ID.String(), nil)
			resultCh <- dialResult{client: client, response: response, err: err}
		}()

		select {
		case <-dialStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("worker handshake did not start")
		}

		deleteSession(t, session.ID.String())

		replacement := requestJSON(t, api.Config.Handler, http.MethodPost, "/v1/sessions", map[string]any{"browser": "chromium"}, "")
		if replacement.Code != http.StatusTooManyRequests {
			t.Errorf("POST /v1/sessions during in-flight attach delete = %d, want %d", replacement.Code, http.StatusTooManyRequests)
		}

		releaseDial()
		result := <-resultCh
		if result.client != nil {
			defer result.client.Close()
		}
		if result.response != nil {
			defer result.response.Body.Close()
		}
		if result.err == nil || result.response == nil || result.response.StatusCode != http.StatusGone {
			status := 0
			if result.response != nil {
				status = result.response.StatusCode
			}
			t.Fatalf("attach after DELETE returned status %d, err=%v; want 410", status, result.err)
		}

		workerClose := receiveClose(t, worker, session.ID)
		if workerClose.Code != websocket.CloseGoingAway {
			t.Fatalf("worker close = %d %q, want 1001", workerClose.Code, workerClose.Text)
		}
		waitForSession(t, queries, session.ID, func(current data.Session) bool {
			return current.Status == data.SessionStatusCompleted
		})

		next := createSession(t, api.URL, "")
		deleteSession(t, next.ID.String())
	})

	t.Run("delete concurrent with upgrade serializes with the upgrade", func(t *testing.T) {
		truncateTables(t, pool)
		worker := newEchoWorker(t)
		insertRelayWorker(t, queries, worker.wsURL(), "chromium", "1.62.1", 1)

		manager := newTestRelayManager(queries, logger, relay.Options{HeartbeatInterval: testHeartbeatInterval})
		relayOwner := New(
			pool,
			queries,
			NoAuthAuthenticator{},
			logger,
			WithRelayManager(manager, "chromium", 5*time.Second),
		)

		hijackEntered := make(chan struct{})
		releaseCh := make(chan struct{})
		var releaseOnce sync.Once
		releaseHijack := func() {
			releaseOnce.Do(func() { close(releaseCh) })
		}
		probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			relayOwner.Handler.ServeHTTP(hijackGateWriter{
				ResponseWriter: w,
				onHijack: func() {
					close(hijackEntered)
					<-releaseCh
				},
			}, r)
		}))
		defer probe.Close()
		defer releaseHijack()

		session := createSession(t, api.URL, "")

		type dialResult struct {
			client *websocket.Conn
			err    error
		}
		dialCh := make(chan dialResult, 1)
		go func() {
			client, _, err := websocket.DefaultDialer.Dial(wsURL(probe.URL)+"/sessions/"+session.ID.String(), nil)
			dialCh <- dialResult{client: client, err: err}
		}()

		select {
		case <-hijackEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("client upgrade did not reach Hijack")
		}

		_, lockErr := pool.Exec(t.Context(), "SELECT id FROM sessions WHERE id = $1 FOR UPDATE NOWAIT", session.ID)
		var pgErr *pgconn.PgError
		if !errors.As(lockErr, &pgErr) || pgErr.Code != "55P03" {
			t.Fatalf("session row lock during upgrade returned %v, want PostgreSQL 55P03 (lock_not_available)", lockErr)
		}

		deleteDone := make(chan int, 1)
		go func() {
			resp := requestJSON(t, api.Config.Handler, http.MethodDelete, "/v1/sessions/"+session.ID.String(), nil, "")
			deleteDone <- resp.Code
		}()

		waitForCondition(t, 2*time.Second, func() bool {
			var waiting int
			err := pool.QueryRow(t.Context(), `
				SELECT count(*)
				FROM pg_stat_activity
				WHERE datname = current_database()
				  AND pid <> pg_backend_pid()
				  AND wait_event_type = 'Lock'
				  AND query LIKE '%TerminateSession%'
			`).Scan(&waiting)
			return err == nil && waiting == 1
		})

		select {
		case code := <-deleteDone:
			t.Fatalf("DELETE returned %d before client upgrade finished", code)
		default:
		}

		releaseHijack()

		result := <-dialCh
		if result.err != nil {
			t.Fatalf("client dial failed: %v", result.err)
		}
		defer result.client.Close()

		if code := <-deleteDone; code != http.StatusNoContent {
			t.Fatalf("DELETE status = %d, want 204", code)
		}

		if err := result.client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("setting client read deadline: %v", err)
		}
		var clientClose *websocket.CloseError
		for {
			_, _, err := result.client.ReadMessage()
			if err == nil {
				continue
			}
			if !errors.As(err, &clientClose) {
				t.Fatalf("ReadMessage() error = %v, want WebSocket close error", err)
			}
			break
		}
		if clientClose.Code != websocket.CloseGoingAway || clientClose.Text != "session terminated" {
			t.Fatalf("client close = %d %q, want 1001 %q", clientClose.Code, clientClose.Text, "session terminated")
		}
		_ = receiveClose(t, worker, session.ID)
		waitForSession(t, queries, session.ID, func(current data.Session) bool {
			return current.Status == data.SessionStatusCompleted
		})
	})

	t.Run("rescuer releases slot if relay owner dies after delete", func(t *testing.T) {
		truncateTables(t, pool)
		worker := newEchoWorker(t)
		workerID := insertRelayWorker(t, queries, worker.wsURL(), "chromium", "1.62.1", 1)
		sessionID := insertTestSession(t, pool, queries, workerID, data.SessionStatusPending)
		if _, err := queries.StartSession(t.Context(), sessionID); err != nil {
			t.Fatal(err)
		}

		deleteSession(t, sessionID.String())

		replacement := requestJSON(t, api.Config.Handler, http.MethodPost, "/v1/sessions", map[string]any{"browser": "chromium"}, "")
		if replacement.Code != http.StatusTooManyRequests {
			t.Fatalf("POST /v1/sessions before expiry = %d, want %d", replacement.Code, http.StatusTooManyRequests)
		}

		if _, err := pool.Exec(t.Context(), "UPDATE sessions SET last_heartbeat = now() - interval '2 minutes' WHERE id = $1", sessionID); err != nil {
			t.Fatalf("backdating session heartbeat: %v", err)
		}
		sweeper := rescuer.New(pool, logger, rescuer.Options{
			WorkerTTL:        time.Hour,
			SessionTTL:       30 * time.Second,
			StalledWorkerTTL: time.Hour,
			Interval:         time.Second,
		})
		summary, err := sweeper.Sweep(t.Context())
		if err != nil {
			t.Fatalf("rescuer Sweep() returned an error: %v", err)
		}
		if summary.ExpiredSessions != 1 {
			t.Fatalf("ExpiredSessions = %d, want 1", summary.ExpiredSessions)
		}

		stored, err := queries.GetSession(t.Context(), sessionID)
		if err != nil {
			t.Fatalf("GetSession() returned an error: %v", err)
		}
		if stored.Status != data.SessionStatusExpired {
			t.Fatalf("expired session status = %q, want %q", stored.Status, data.SessionStatusExpired)
		}

		next := createSession(t, api.URL, "")
		deleteSession(t, next.ID.String())
	})
}

type hijackGateWriter struct {
	http.ResponseWriter
	onHijack func()
}

func (w hijackGateWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.onHijack()
	return w.ResponseWriter.(http.Hijacker).Hijack()
}
