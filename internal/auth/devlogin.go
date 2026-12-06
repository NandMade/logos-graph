package auth

import "net/http"

// DevLogin is a stand-in for Auth0 during local development
// (LOGOS_DEV_LOGIN=1). It signs everyone in as one local parent/admin.
// cmd/logos refuses to enable it when the base URL is https.
type DevLogin struct {
	Sessions *Sessions
	OnLogin  func(*http.Request, User)
}

func (d DevLogin) Login(w http.ResponseWriter, r *http.Request) {
	u := User{Sub: "dev|local", Name: "Local Developer", Email: "dev@localhost", Roles: []string{RoleParent, RoleAdmin}}
	if d.OnLogin != nil {
		d.OnLogin(r, u)
	}
	if err := d.Sessions.Issue(w, u); err != nil {
		http.Error(w, "dev login failed", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, SafeReturnTo(r.URL.Query().Get("return_to")), http.StatusFound)
}

func (d DevLogin) Callback(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusFound)
}

func (d DevLogin) Logout(w http.ResponseWriter, r *http.Request) {
	d.Sessions.Clear(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
