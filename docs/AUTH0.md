# Auth0 setup

1. Create a **Regular Web Application**.
   * Allowed Callback URLs: `https://YOUR_HOST/callback` (and `http://localhost:8080/callback`)
   * Allowed Logout URLs: `https://YOUR_HOST/`
2. Enable RBAC on an API or use Auth0 Roles; create roles `parent` and `admin`.
3. Add a **Post Login Action** that copies roles into the ID token under a
   namespaced claim (must match `AUTH0_ROLES_CLAIM`):

   ```js
   exports.onExecutePostLogin = async (event, api) => {
     const ns = 'https://logosgraph.org/roles';
     api.idToken.setCustomClaim(ns, event.authorization?.roles ?? []);
   };
   ```
4. Set `AUTH0_DOMAIN`, `AUTH0_CLIENT_ID`, `AUTH0_CLIENT_SECRET`,
   `AUTH0_CALLBACK_URL`, `AUTH0_LOGOUT_URL` and `LOGOS_SESSION_KEY`
   (`openssl rand -base64 48`). With an `https://` `LOGOS_BASE_URL`, cookies are `Secure`.

New sign-ups without a role can still track their own students; only `/admin`
checks the `admin` role. Give every family the `parent` role by default in the
same Action if you prefer explicit roles.
