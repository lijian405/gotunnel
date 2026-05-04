package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"github.com/gotunnel/gotunnel/internal/webui"
	"golang.org/x/crypto/bcrypt"
)

const jwtCtxKey = "jwt_claims"

// AuditEntry records mutating API calls for admin review.
type AuditEntry struct {
	Time   time.Time `json:"time"`
	User   string    `json:"user"`
	Method string    `json:"method"`
	Path   string    `json:"path"`
	IP     string    `json:"ip"`
}

type loginRec struct {
	fails       int
	lockedUntil time.Time
}

// WebServer hosts REST + WebSocket + embedded SPA.
type WebServer struct {
	srv *Server

	engine *gin.Engine
	http   *http.Server

	loginMu sync.Mutex
	login   map[string]*loginRec

	auditMu  sync.Mutex
	audit    []AuditEntry
	auditMax int

	upgrader websocket.Upgrader

	// indexHTML is embedded SPA shell (read once; avoid FileFromFS redirect loop).
	indexHTML []byte
}

func NewWebServer(s *Server) (*WebServer, error) {
	uiFS, err := webui.FS()
	if err != nil {
		return nil, err
	}
	indexHTML, err := fs.ReadFile(uiFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("webui index.html: %w", err)
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	w := &WebServer{
		srv:       s,
		engine:    r,
		login:     make(map[string]*loginRec),
		auditMax:  500,
		indexHTML: indexHTML,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}

	w.http = &http.Server{
		Addr:         s.cfg.Web.Addr,
		Handler:      r,
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 0,
	}

	r.Use(w.corsMiddleware())
	r.POST("/api/auth/login", w.handleLogin)

	api := r.Group("/api")
	api.Use(w.jwtMiddleware())
	api.Use(w.auditMiddleware())
	{
		api.POST("/auth/logout", w.handleLogout)
		api.PUT("/auth/password", w.handlePassword)

		api.GET("/stats", w.handleStats)
		api.GET("/clients", w.handleClients)
		api.GET("/clients/:id", w.handleClientDetail)
		api.DELETE("/clients/:id", w.handleClientDelete)

		api.GET("/tunnels", w.handleTunnels)
		api.PUT("/tunnels/:client_id/:tunnel_name/status", w.handleTunnelStatus)
		api.GET("/tunnels/:client_id/:tunnel_name/traffic", w.handleTunnelTraffic)

		api.GET("/acl", w.handleACLList)
		api.POST("/acl", w.handleACLAdd)
		api.DELETE("/acl/:id", w.handleACLDelete)

		api.GET("/settings", w.handleSettingsGet)
		api.PUT("/settings", w.handleSettingsPut)

		api.GET("/logs", w.handleLogsQuery)
	}

	r.GET("/ws/logs", w.handleWSLogs)
	r.GET("/ws/stats", w.handleWSStats)

	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api") || strings.HasPrefix(path, "/ws") {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "text/html; charset=utf-8", w.indexHTML)
	})

	return w, nil
}

func (w *WebServer) Run() error {
	if w.srv.cfg.Web.TLSEnabled {
		return w.http.ListenAndServeTLS("server.crt", "server.key")
	}
	return w.http.ListenAndServe()
}

func (w *WebServer) Shutdown(ctx context.Context) error {
	return w.http.Shutdown(ctx)
}

func (w *WebServer) pushAudit(e AuditEntry) {
	w.auditMu.Lock()
	w.audit = append(w.audit, e)
	if len(w.audit) > w.auditMax {
		w.audit = w.audit[len(w.audit)-w.auditMax:]
	}
	w.auditMu.Unlock()
}

func (w *WebServer) corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		o := c.Request.Header.Get("Origin")
		if o != "" {
			c.Header("Access-Control-Allow-Origin", o)
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Credentials", "true")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (w *WebServer) jwtMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
			return
		}
		raw := strings.TrimPrefix(h, "Bearer ")
		claims := jwt.MapClaims{}
		tok, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
			return []byte(w.srv.cfg.Web.JWTSecret), nil
		})
		if err != nil || !tok.Valid {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		c.Set(jwtCtxKey, claims)
		c.Next()
	}
}

func (w *WebServer) auditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if c.Writer.Status() >= 400 {
			return
		}
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodDelete:
			w.pushAudit(AuditEntry{
				Time:   time.Now(),
				User:   claimsUser(c),
				Method: c.Request.Method,
				Path:   c.Request.URL.Path,
				IP:     c.ClientIP(),
			})
		}
	}
}

func claimsUser(c *gin.Context) string {
	v, ok := c.Get(jwtCtxKey)
	if !ok {
		return ""
	}
	cl, ok := v.(jwt.MapClaims)
	if !ok {
		return ""
	}
	if u, ok := cl["sub"].(string); ok {
		return u
	}
	return ""
}

func (w *WebServer) handleLogin(c *gin.Context) {
	ip := c.ClientIP()
	w.loginMu.Lock()
	rec := w.login[ip]
	if rec == nil {
		rec = &loginRec{}
		w.login[ip] = rec
	}
	if time.Now().Before(rec.lockedUntil) {
		w.loginMu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "locked out"})
		return
	}
	w.loginMu.Unlock()

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	if body.Username != w.srv.cfg.Web.Username || !w.srv.CompareWebPassword(body.Password) {
		w.loginMu.Lock()
		rec, ok := w.login[ip]
		if !ok {
			rec = &loginRec{}
			w.login[ip] = rec
		}
		rec.fails++
		max := w.srv.cfg.Web.LoginMaxAttempts
		if max <= 0 {
			max = 5
		}
		lockSec := w.srv.cfg.Web.LoginLockoutSeconds
		if lockSec <= 0 {
			lockSec = 600
		}
		if rec.fails >= max {
			rec.lockedUntil = time.Now().Add(time.Duration(lockSec) * time.Second)
			rec.fails = 0
		}
		w.loginMu.Unlock()
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	w.loginMu.Lock()
	if r := w.login[ip]; r != nil {
		r.fails = 0
		r.lockedUntil = time.Time{}
	}
	w.loginMu.Unlock()

	exp := time.Now().Add(time.Duration(w.srv.cfg.Web.JWTExpireSeconds) * time.Second)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": body.Username,
		"exp": exp.Unix(),
	})
	signed, err := tok.SignedString([]byte(w.srv.cfg.Web.JWTSecret))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "token"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": signed, "expires_at": exp.Unix()})
}

func (w *WebServer) handleLogout(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handlePassword(c *gin.Context) {
	var body struct {
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash"})
		return
	}
	w.srv.SetWebPasswordHash(hash)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handleStats(c *gin.Context) {
	clients := w.srv.SnapshotClients()
	tunnels := 0
	for _, cl := range clients {
		tunnels += len(cl.Tunnels)
	}
	c.JSON(http.StatusOK, gin.H{
		"clients":       len(clients),
		"tunnels":       tunnels,
		"active_conns":  w.srv.stats.ActiveConns.Load(),
		"bytes_up":      w.srv.stats.BytesUp.Load(),
		"bytes_down":    w.srv.stats.BytesDown.Load(),
		"uptime_sec":    int(time.Since(w.srv.stats.StartTime).Seconds()),
		"version":       w.srv.version,
		"goroutines":    snapshotGoroutines(),
	})
}

func snapshotGoroutines() int {
	return runtime.NumGoroutine()
}

func (w *WebServer) handleClients(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"clients": w.srv.SnapshotClients()})
}

func (w *WebServer) handleClientDetail(c *gin.Context) {
	id := c.Param("id")
	sess, ok := w.srv.GetSession(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusOK, sess.snapshot())
}

func (w *WebServer) handleClientDelete(c *gin.Context) {
	id := c.Param("id")
	if !w.srv.DisconnectClient(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handleTunnels(c *gin.Context) {
	var rows []TunnelSnapshot
	for _, cl := range w.srv.SnapshotClients() {
		for _, t := range cl.Tunnels {
			rows = append(rows, t)
		}
	}
	c.JSON(http.StatusOK, gin.H{"tunnels": rows})
}

func (w *WebServer) handleTunnelStatus(c *gin.Context) {
	clientID := c.Param("client_id")
	name := c.Param("tunnel_name")
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	if !w.srv.SetTunnelEnabled(clientID, name, body.Enabled) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	w.srv.bus.EmitClientsUpdate()
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handleTunnelTraffic(c *gin.Context) {
	_, _ = c.Param("client_id"), c.Param("tunnel_name")
	c.JSON(http.StatusOK, gin.H{"points": w.srv.stats.SnapshotTrafficRing(120)})
}

func (w *WebServer) handleACLList(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"rules": w.srv.acl.List()})
}

func (w *WebServer) handleACLAdd(c *gin.Context) {
	var rule ACLRule
	if err := c.ShouldBindJSON(&rule); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	r := w.srv.acl.Add(rule)
	c.JSON(http.StatusOK, r)
}

func (w *WebServer) handleACLDelete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad id"})
		return
	}
	if !w.srv.acl.Delete(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handleSettingsGet(c *gin.Context) {
	tok := w.srv.getToken()
	masked := "(empty)"
	if len(tok) > 4 {
		masked = "****" + tok[len(tok)-4:]
	}
	c.JSON(http.StatusOK, gin.H{
		"tunnel_token_masked": masked,
		"log_level":           w.srv.cfg.Log.Level,
		"control_addr":        w.srv.AddrControl(),
		"data_addr":           w.srv.AddrData(),
	})
}

func (w *WebServer) handleSettingsPut(c *gin.Context) {
	var body struct {
		TunnelToken string `json:"tunnel_token"`
		LogLevel    string `json:"log_level"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	if body.TunnelToken != "" {
		w.srv.SetRuntimeToken(body.TunnelToken)
	}
	if body.LogLevel != "" {
		w.srv.cfg.Log.Level = body.LogLevel
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (w *WebServer) handleLogsQuery(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"logs": w.srv.bus.RecentLogs()})
}

func (w *WebServer) parseWSJWT(raw string) bool {
	claims := jwt.MapClaims{}
	tok, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		return []byte(w.srv.cfg.Web.JWTSecret), nil
	})
	return err == nil && tok.Valid
}

func (w *WebServer) handleWSLogs(c *gin.Context) {
	token := c.Query("token")
	h := c.GetHeader("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimPrefix(h, "Bearer ")
	}
	if token == "" || !w.parseWSJWT(token) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	conn, err := w.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ch := w.srv.bus.SubscribeLogs(128)
	defer w.srv.bus.UnsubscribeLogs(ch)
	conn.SetWriteDeadline(time.Now().Add(60 * time.Second))
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(e)
			if err != nil {
				continue
			}
			if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
				return
			}
		case <-c.Request.Context().Done():
			return
		}
	}
}

func (w *WebServer) handleWSStats(c *gin.Context) {
	token := c.Query("token")
	if token == "" || !w.parseWSJWT(token) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	conn, err := w.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			clients := w.srv.SnapshotClients()
			tunnels := 0
			for _, cl := range clients {
				tunnels += len(cl.Tunnels)
			}
			msg := gin.H{
				"clients":      len(clients),
				"tunnels":      tunnels,
				"bytes_up":     w.srv.stats.BytesUp.Load(),
				"bytes_down":   w.srv.stats.BytesDown.Load(),
				"conn_attempts": w.srv.stats.ConnAttempts.Load(),
			}
			b, _ := json.Marshal(msg)
			if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
				return
			}
		case <-c.Request.Context().Done():
			return
		}
	}
}

