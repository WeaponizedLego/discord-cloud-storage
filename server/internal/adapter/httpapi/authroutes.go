package httpapi

import (
	"crypto/hmac"
	"net/http"
	"net/url"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

func (s *Server) callbackURL() string { return s.cfg.PublicURL + "/auth/callback" }

// login starts the OAuth code grant.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	state := s.cfg.NewState()
	s.setCookie(w, stateCookie, state, stateMaxAge)
	q := url.Values{
		"client_id":     {s.cfg.ClientID},
		"response_type": {"code"},
		"scope":         {"identify guilds"},
		"redirect_uri":  {s.callbackURL()},
		"state":         {state},
	}
	http.Redirect(w, r, s.cfg.AuthorizeURL+"?"+q.Encode(), http.StatusFound)
}

// callback finishes sign-in and sends the user home; the web app then opens
// their last vault, or the server picker if there is none.
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c, err := r.Cookie(stateCookie)
	if err != nil || q.Get("state") == "" || !hmac.Equal([]byte(c.Value), []byte(q.Get("state"))) {
		http.Redirect(w, r, s.cfg.PublicURL+"/login?error=state", http.StatusFound)
		return
	}
	s.setCookie(w, stateCookie, "", -1)
	if q.Get("error") != "" || q.Get("code") == "" {
		http.Redirect(w, r, s.cfg.PublicURL+"/login?error=denied", http.StatusFound)
		return
	}
	sess, err := s.auth.Login(r.Context(), q.Get("code"), s.callbackURL())
	if err != nil {
		s.cfg.Log.Warn("login failed", "err", err)
		http.Redirect(w, r, s.cfg.PublicURL+"/login?error=login", http.StatusFound)
		return
	}
	s.setCookie(w, sessionCookie, sess.ID, sessionMaxAge)
	http.Redirect(w, r, s.cfg.PublicURL+"/", http.StatusFound)
}

// botCallback is where Discord returns after the bot was added to a guild.
// The UI then provisions the channels (with its animation).
func (s *Server) botCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	guild := domain.GuildID(q.Get("guild_id"))
	c, _ := r.Cookie(sessionCookie)
	if q.Get("error") != "" || guild == "" {
		http.Redirect(w, r, s.cfg.PublicURL+"/connect?error=denied", http.StatusFound)
		return
	}
	if !hmac.Equal([]byte(q.Get("state")), []byte(s.inviteState(c.Value, guild))) {
		http.Redirect(w, r, s.cfg.PublicURL+"/connect?error=state", http.StatusFound)
		return
	}
	http.Redirect(w, r, s.cfg.PublicURL+"/connect?"+url.Values{"guild": {string(guild)}, "provisioned": {"1"}}.Encode(), http.StatusFound)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.auth.Logout(r.Context(), c.Value); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	s.setCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
