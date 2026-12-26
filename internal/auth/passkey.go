package auth

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// PasskeyManager owns WebAuthn configuration and short-lived challenges.
type PasskeyManager struct {
	wa   *webauthn.WebAuthn
	rpID string

	mu       sync.Mutex
	sessions map[string]passkeySession
}

type passkeySession struct {
	data    webauthn.SessionData
	userID  string
	expires time.Time
}

// NewPasskeyManager builds a manager for the given RP id and origins.
func NewPasskeyManager(rpID, rpName string, origins []string) (*PasskeyManager, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: rpName,
		RPID:          rpID,
		RPOrigins:     origins,
	})
	if err != nil {
		return nil, err
	}
	return &PasskeyManager{wa: wa, rpID: rpID, sessions: map[string]passkeySession{}}, nil
}

// RPID returns the configured relying party id.
func (m *PasskeyManager) RPID() string { return m.rpID }

// PasskeyUser adapts a Kernpad user + credentials to webauthn.User.
type PasskeyUser struct {
	ID          string
	Name        string
	DisplayName string
	Creds       []webauthn.Credential
}

func (u *PasskeyUser) WebAuthnID() []byte                         { return []byte(u.ID) }
func (u *PasskeyUser) WebAuthnName() string                       { return u.Name }
func (u *PasskeyUser) WebAuthnDisplayName() string                { return u.DisplayName }
func (u *PasskeyUser) WebAuthnCredentials() []webauthn.Credential { return u.Creds }

// BeginRegistration returns creation options and a flow token.
func (m *PasskeyManager) BeginRegistration(u *PasskeyUser) (*protocol.CredentialCreation, string, error) {
	opts, data, err := m.wa.BeginRegistration(u)
	if err != nil {
		return nil, "", err
	}
	token := RandomToken(24)
	m.put(token, passkeySession{data: *data, userID: u.ID, expires: time.Now().Add(5 * time.Minute)})
	return opts, token, nil
}

// FinishRegistration validates the browser response.
func (m *PasskeyManager) FinishRegistration(u *PasskeyUser, token string, r *http.Request) (*webauthn.Credential, error) {
	sess, ok := m.take(token, u.ID)
	if !ok {
		return nil, errors.New("challenge expired")
	}
	return m.wa.FinishRegistration(u, sess, r)
}

// BeginLogin returns assertion options and a flow token.
func (m *PasskeyManager) BeginLogin() (*protocol.CredentialAssertion, string, error) {
	opts, data, err := m.wa.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", err
	}
	token := RandomToken(24)
	m.put(token, passkeySession{data: *data, expires: time.Now().Add(5 * time.Minute)})
	return opts, token, nil
}

// FinishLogin validates a discoverable assertion and resolves the owner.
func (m *PasskeyManager) FinishLogin(token string, r *http.Request, load func(userID []byte) (*PasskeyUser, error)) (*webauthn.Credential, *PasskeyUser, error) {
	sess, ok := m.take(token, "")
	if !ok {
		return nil, nil, errors.New("challenge expired")
	}
	var resolved *PasskeyUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := load(userHandle)
		if err != nil {
			return nil, err
		}
		resolved = u
		return u, nil
	}
	user, cred, err := m.wa.FinishPasskeyLogin(handler, sess, r)
	if err != nil {
		return nil, nil, err
	}
	if resolved == nil {
		if pu, ok := user.(*PasskeyUser); ok {
			resolved = pu
		}
	}
	return cred, resolved, nil
}

func (m *PasskeyManager) put(token string, s passkeySession) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.sessions {
		if time.Now().After(v.expires) {
			delete(m.sessions, k)
		}
	}
	m.sessions[token] = s
}

func (m *PasskeyManager) take(token, userID string) (webauthn.SessionData, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[token]
	if !ok || time.Now().After(s.expires) {
		delete(m.sessions, token)
		return webauthn.SessionData{}, false
	}
	if userID != "" && s.userID != userID {
		return webauthn.SessionData{}, false
	}
	delete(m.sessions, token)
	return s.data, true
}
