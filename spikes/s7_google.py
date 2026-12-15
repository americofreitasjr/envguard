"""Spike S7 (descartável): o Google força reautenticação a cada pedido?

Uso: python3 s7_google.py <client_secret.json> <variante> [login_hint]
Variantes: max_age0 | padrao | consent

Imprime só claims de diagnóstico. Nunca imprime tokens. O ID token NÃO é
verificado criptograficamente aqui (spike); o MVP usa go-oidc.
"""
import base64, hashlib, http.server, json, os, secrets, shutil, subprocess, sys, time
import urllib.parse, urllib.request, webbrowser

cfg_path, variante = sys.argv[1], sys.argv[2]
hint = sys.argv[3] if len(sys.argv) > 3 else None
c = json.load(open(cfg_path))["installed"]

b64 = lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode()
verifier = b64(secrets.token_bytes(32))
challenge = b64(hashlib.sha256(verifier.encode()).digest())
state, nonce = b64(secrets.token_bytes(16)), b64(secrets.token_bytes(16))
resultado = {}

class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        q = urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query)
        if not self.path.startswith("/callback"):
            self.send_response(404); self.end_headers(); return
        resultado.update({k: v[0] for k, v in q.items()})
        self.send_response(200); self.send_header("Content-Type", "text/html; charset=utf-8"); self.end_headers()
        self.wfile.write("<h3>Spike S7: pode fechar esta aba.</h3>".encode())
    def log_message(self, *a): pass

srv = http.server.HTTPServer(("127.0.0.1", 0), H)
redirect = f"http://127.0.0.1:{srv.server_address[1]}/callback"
params = {
    "client_id": c["client_id"], "redirect_uri": redirect, "response_type": "code",
    "scope": "openid email", "state": state, "nonce": nonce,
    "code_challenge": challenge, "code_challenge_method": "S256",
}
if variante == "max_age0": params["max_age"] = "0"
elif variante == "consent": params["prompt"] = "consent"
if hint: params["login_hint"] = hint
url = c["auth_uri"] + "?" + urllib.parse.urlencode(params)

pedido_em = time.time()
print(f"[S7] variante={variante} callback={redirect}", flush=True)
print(f"[S7] se o navegador não abrir: {url}", flush=True)
if shutil.which("wslview"): subprocess.Popen(["wslview", url], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
else: webbrowser.open(url)

srv.timeout = 1
limite = time.time() + 180
while not resultado and time.time() < limite:
    srv.handle_request()
if not resultado:
    sys.exit("[S7] tempo esgotado (180 s)")
if "error" in resultado:
    sys.exit(f"[S7] Google devolveu erro: {resultado['error']}")
assert resultado.get("state") == state, "state divergente"

dados = urllib.parse.urlencode({
    "code": resultado["code"], "client_id": c["client_id"], "client_secret": c["client_secret"],
    "redirect_uri": redirect, "grant_type": "authorization_code", "code_verifier": verifier,
}).encode()
tok = json.load(urllib.request.urlopen(c["token_uri"], dados))
p = tok["id_token"].split(".")[1]
claims = json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))
agora = time.time()
at = claims.get("auth_time")
print(json.dumps({
    "variante": variante,
    "segundos_ate_callback": round(agora - pedido_em, 1),
    "iss": claims.get("iss"),
    "aud_confere": claims.get("aud") == c["client_id"],
    "email": claims.get("email"),
    "email_verified": claims.get("email_verified"),
    "nonce_confere": claims.get("nonce") == nonce,
    "auth_time_presente": at is not None,
    "segundos_desde_auth_time": None if at is None else round(agora - at),
    "amr": claims.get("amr"),
    "refresh_token_recebido": "refresh_token" in tok,
}, indent=2, ensure_ascii=False))
del tok, claims
