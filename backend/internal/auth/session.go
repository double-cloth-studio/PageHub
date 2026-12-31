package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
	"golang.org/x/crypto/argon2"
)

const SessionLifetime = 7 * 24 * time.Hour

type Password struct {
	Salt    string `json:"salt"`
	Hash    string `json:"hash"`
	Version int    `json:"version"`
}

// PasswordChange 只在 Manager 和 Runner 间传递，旧盐用来检测并发重设。
type PasswordChange struct {
	PreviousSalt string   `json:"previousSalt"`
	Next         Password `json:"next"`
}

var ErrPasswordWrite = errors.New("未能确认密码已更新，请重新登录或稍后重试")

type Session struct {
	CSRF    string
	Expires time.Time
	Origin  string
	Salt    string
}
type attempt struct {
	Count int
	Since time.Time
}
type Store struct {
	mu           sync.Mutex
	verifyMu     sync.Mutex
	sessions     map[string]Session
	file         string
	passwordFile string
	attempts     map[string]attempt
}

func random() string {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func validatePassword(password string) error {
	if len(password) > 256 {
		return errors.New("密码不能超过 256 字节")
	}
	if utf8.RuneCountInString(password) < 6 {
		return errors.New("密码至少需要 6 个字符")
	}
	if strings.TrimSpace(password) != password || strings.ContainsAny(password, "\r\n") {
		return errors.New("密码不能包含换行或首尾空白")
	}
	return nil
}

func hashPassword(password string) Password {
	salt := random()
	hash := argon2.IDKey([]byte(password), []byte(salt), 3, 64*1024, 2, 32)
	return Password{Salt: salt, Hash: base64.RawStdEncoding.EncodeToString(hash), Version: 1}
}

func SetPassword(path, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	return registry.WriteJSON(path, hashPassword(password), 0640)
}

// Apply 在 Runner 持有平台锁时执行。网页不能初始化密码或覆盖命令行刚重设的密码。
func (change PasswordChange) Apply(file string) error {
	previous, err := readPassword(file)
	if err != nil || previous.Salt != change.PreviousSalt || previous.Salt == change.Next.Salt {
		return errors.New("管理密码已变化或尚未设置")
	}
	salt, saltErr := base64.RawURLEncoding.DecodeString(change.Next.Salt)
	hash, hashErr := base64.RawStdEncoding.DecodeString(change.Next.Hash)
	if change.Next.Version != 1 || saltErr != nil || len(salt) != 32 || hashErr != nil || len(hash) != 32 {
		return errors.New("新密码配置无效")
	}
	return registry.WriteJSON(file, change.Next, 0640)
}

func (s *Store) ChangePassword(file, current, next string, r *http.Request, commit func(PasswordChange) error) error {
	if err := validatePassword(next); err != nil {
		return err
	}
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	if !s.Authorized(r) {
		return errors.New("登录已失效，请重新登录")
	}
	salt, err := s.verifyPasswordLocked(file, current, r.RemoteAddr)
	if err != nil {
		return err
	}
	if current == next {
		return errors.New("新密码不能与当前密码相同")
	}
	change := PasswordChange{PreviousSalt: salt, Next: hashPassword(next)}
	if err := commit(change); err != nil {
		return ErrPasswordWrite
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.sessions)
	// 即使清理文件失败，旧盐也无法通过恢复校验。
	if err := s.save(); err != nil {
		log.Printf("旧会话已失效，未能清理会话文件: %v", err)
	}
	return nil
}

// VerifyPassword 串行运行 Argon2，独立于已登录会话的读取和注销。
func (s *Store) VerifyPassword(file, password, remote string) error {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	_, err := s.verifyPasswordLocked(file, password, remote)
	return err
}

func (s *Store) verifyPasswordLocked(file, password, remote string) (string, error) {
	if s.attempts == nil {
		s.attempts = map[string]attempt{}
	}
	now := time.Now()
	host, _, _ := net.SplitHostPort(remote)
	for key, value := range s.attempts {
		if now.Sub(value.Since) > 10*time.Minute {
			delete(s.attempts, key)
		}
	}
	a := s.attempts[host]
	if a.Count >= 5 || (a.Count == 0 && len(s.attempts) >= 1024) {
		return "", errors.New("登录尝试过多，请在十分钟后重试")
	}
	if a.Count == 0 {
		a.Since = now
	}
	a.Count++
	s.attempts[host] = a
	stored, err := readPassword(file)
	if err != nil {
		return "", err
	}
	expected, err := base64.RawStdEncoding.DecodeString(stored.Hash)
	if err != nil || len(expected) != 32 || len(password) > 256 {
		return "", errors.New("密码错误，请重试")
	}
	hash := argon2.IDKey([]byte(password), []byte(stored.Salt), 3, 64*1024, 2, 32)
	if subtle.ConstantTimeCompare(hash, expected) != 1 {
		return "", errors.New("密码错误，请重试")
	}
	delete(s.attempts, host)
	return stored.Salt, nil
}

func readPassword(file string) (Password, error) {
	var stored Password
	data, err := os.ReadFile(file)
	if err != nil {
		return stored, errors.New("尚未设置管理员密码，请在部署主机运行 sudo pagehub admin set-password")
	}
	if json.Unmarshal(data, &stored) != nil || stored.Version != 1 || stored.Salt == "" {
		return stored, errors.New("密码配置无效")
	}
	return stored, nil
}

// LoadSessions 仅在 Manager 启动时调用。重设密码会生成新盐，旧登录无法恢复。
func (s *Store) LoadSessions(file, passwordFile string) error {
	s.file = file
	s.passwordFile = passwordFile
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved map[string]Session
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	stored, err := readPassword(passwordFile)
	if err != nil {
		return err
	}
	now := time.Now()
	for key, session := range saved {
		if session.Salt != stored.Salt || session.CSRF == "" || !now.Before(session.Expires) {
			delete(saved, key)
		}
	}
	s.sessions = saved
	return nil
}

func (s *Store) save() error {
	if s.file == "" {
		return nil
	}
	return registry.WriteJSON(s.file, s.sessions, 0600)
}

// 服务端只保存随机会话 ID 的摘要。
func sessionKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Store) Login(file, password string, r *http.Request) (string, string, error) {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	salt, err := s.verifyPasswordLocked(file, password, r.RemoteAddr)
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passwordFile = file
	if s.sessions == nil {
		s.sessions = map[string]Session{}
	}
	now := time.Now()
	for key, value := range s.sessions {
		if value.Salt != salt || !now.Before(value.Expires) {
			delete(s.sessions, key)
		}
	}
	if len(s.sessions) >= 100 {
		return "", "", errors.New("管理会话已达上限")
	}
	id, csrf := random(), random()
	key := sessionKey(id)
	s.sessions[key] = Session{CSRF: csrf, Expires: now.Add(SessionLifetime), Origin: requestOrigin(r), Salt: salt}
	if err := s.save(); err != nil {
		delete(s.sessions, key)
		return "", "", errors.New("无法保存登录状态")
	}
	return id, csrf, nil
}

type gatewayOriginKey struct{}

func requestOrigin(r *http.Request) string {
	if origin, ok := r.Context().Value(gatewayOriginKey{}).(string); ok {
		return origin
	}
	if r.TLS != nil {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func loopback(r *http.Request) bool {
	host := r.Host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]"
}

// 网关前的 TLS 可能由外部代理终止。只使用部署时指定的公开地址，不信任转发协议头。
func GatewayRequest(r *http.Request, publicOrigin string) (*http.Request, bool) {
	origin := "https://" + r.Host
	if !strings.EqualFold(origin, strings.TrimSuffix(publicOrigin, ":443")) {
		if !loopback(r) {
			return nil, false
		}
		origin = "http://" + r.Host
	}
	r = r.WithContext(context.WithValue(r.Context(), gatewayOriginKey{}, origin))
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") == "" {
		return nil, false
	}
	return r, SafeOrigin(r)
}

func SafeOrigin(r *http.Request) bool {
	if r.Context().Value(gatewayOriginKey{}) == nil && !loopback(r) {
		return false
	}
	origin := r.Header.Get("Origin")
	return (origin == "" || origin == requestOrigin(r)) && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}

func (s *Store) Resume(r *http.Request) (Session, bool) {
	cookie, err := r.Cookie("pagehub_admin")
	if err != nil || !SafeOrigin(r) {
		return Session{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := sessionKey(cookie.Value)
	value, ok := s.sessions[key]
	if !ok || !time.Now().Before(value.Expires) {
		delete(s.sessions, key)
		return Session{}, false
	}
	if value.Origin != requestOrigin(r) {
		return Session{}, false
	}
	// 命令行重设和 Runner 回包丢失时，也要立即拒绝旧会话。
	stored, err := readPassword(s.passwordFile)
	if err != nil || stored.Salt != value.Salt {
		return Session{}, false
	}
	return value, true
}

func (s *Store) Authorized(r *http.Request) bool {
	session, ok := s.Resume(r)
	return ok && subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) == 1
}

func (s *Store) Logout(r *http.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cookie, err := r.Cookie("pagehub_admin"); err == nil {
		delete(s.sessions, sessionKey(cookie.Value))
		return s.save()
	}
	return nil
}

func Cookie(w http.ResponseWriter, r *http.Request, value string) {
	maxAge := int(SessionLifetime.Seconds())
	if value == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: "pagehub_admin", Value: value, Path: "/admin/api", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(requestOrigin(r), "https://"), SameSite: http.SameSiteStrictMode,
	})
}
