# vault

A client for HashiCorp Vault and OpenBao, written in [BinX](https://binx-lang.org): for programs that keep their passwords, keys and certificates there. It signs in, keeps its token and its leases good while the program runs, and has typed calls for every engine that most programs use.

```
import vault

type Login {
  user: String
  #[Sensitive]
  password: String
}

fn main() -> ! {
  let client = vault.connect()                           // VAULT_ADDR, VAULT_TOKEN
  let shop: Login = client.kv("secret").read("shop/db")
  print("signing in as {shop.user}")
}
```

**It hasn't been tried against a real Vault or OpenBao yet.** It was written from their public documentation, and its tests talk to pretend servers. `interop/` has a test for a real one, [ready to run](#tests). If something behaves differently, please open an issue.

## Contents

- [Compared with Go and Rust](#compared-with-go-and-rust)
- [Installing](#installing)
- [What it stops](#what-it-stops)
- [Making a client](#making-a-client) and [the variables](#the-variables)
- [Signing in](#signing-in) and [the token](#the-token)
- [Any path](#any-path)
- [Key/value secrets](#keyvalue-secrets)
- [Passwords for databases](#passwords-for-databases) and [leases](#leases)
- [Transit](#transit), [certificates](#certificates), [SSH](#ssh), [TOTP](#totp), [AWS](#aws), [cubbyhole](#cubbyhole)
- [Wrapped answers](#wrapped-answers)
- [Tokens for others](#tokens-for-others), [people and groups](#people-and-groups)
- [Running a Vault](#running-a-vault)
- [Failures](#failures) and [trying again](#trying-again)
- [Several servers](#several-servers)
- [Tracing](#tracing)
- [Settings](#settings)
- [Limits](#limits)
- [Speed](#speed)
- [Tests](#tests)

## Compared with Go and Rust

Go's column is HashiCorp's own `github.com/hashicorp/vault/api` 1.23 with its `api/auth` packages; Rust's is `vaultrs` 0.7.4. "By path" means that the library reaches it, without a function or a type for it. As of December 2026.

| | vault | Go | Rust |
|---|---|---|---|
| **Signing in** | | | |
| Token, AppRole, userpass, AWS IAM, Kubernetes | yes | yes | yes |
| AppRole with a wrapped secret id, whose origin is checked | yes | wrapped, not checked | by hand |
| LDAP, Google Cloud, Azure | yes | yes | no |
| JWT | yes | by path | yes |
| A person's browser (OIDC) | yes | no | the two calls |
| TLS certificate | yes | yes | yes |
| RADIUS, Okta, GitHub | yes | by path | no |
| Kerberos, OCI, AliCloud, Cloud Foundry | [no](#limits) | by path | no |
| A second factor at the sign-in | yes | yes | no |
| A way of your own | yes | yes | no |
| **Tokens and leases** | | | |
| Token renewed in the background | yes | with a watcher that you run | no |
| Signs in again by itself, also after a revocation | yes | no | no |
| Leases renewed, and replaced before they end | yes | renewed, with a watcher | no |
| **Secrets** | | | |
| Key/value 1 and 2, check-and-set, metadata, undelete, destroy | yes | yes | yes |
| Patch, roll back, a change that loses nobody else's | yes | patch, roll back | no |
| Database: credentials, roles, connections, static roles | yes | by path | yes |
| Transit: encrypt, decrypt, rewrap, sign, verify, HMAC, data keys | yes | by path | yes |
| Transit: batches, CMAC, importing keys | yes | by path | no |
| PKI: issue, sign, revoke, roles, authorities, lists | yes | by path | yes |
| SSH: certificates and one-time passwords | yes | yes | yes |
| TOTP | yes | by path | no |
| AWS keys | yes | by path | yes |
| Cubbyhole | yes | by path | no |
| Identity: entities, aliases, groups | yes | by path | yes |
| Response wrapping | yes | yes | yes |
| **Running a Vault** | | | |
| Health, seal, mounts, ways to sign in, policies, capabilities | yes | yes | partly |
| Audit devices, first keys, rekeying, root tokens, Raft, snapshots | yes | yes | no |
| Namespaces, rate limits | yes | by path | no |
| Any other path, with your types | yes | a map, or by hand | with a type of request |
| **The network** | | | |
| Backoff, `Retry-After` | yes | yes | no |
| Only what is safe to repeat is repeated | yes | no: every 5xx | |
| Redirects of a standby server | to servers you know | to any | to any |
| Read your own writes in a cluster | yes, on | yes, off | no |
| Vault Agent, Unix sockets | yes | yes | address only |
| Vault's variables | yes | yes | some |
| Tracing without secrets | yes | your own wrapper | `tracing` |

## Installing

```sh
binx add github.com/binx-packages/vault
```

It reaches the network, files (certificates, tokens, snapshots) and the environment. `binx.json` has to allow it:

```json
"permissions": {
  "vault": ["network", "files", "environment"]
}
```

## What it stops

A Vault token opens everything its policies allow. These protections are on without asking for them, and each has a test that attacks it.

| What goes wrong | What happens here | To change it |
|---|---|---|
| A redirect takes the token to another server | Followed once, only to the same server | `redirect_to: ["https://vault-2..."]`, `redirects` |
| A redirect goes from `https://` to `http://` | Refused | |
| The address is `http://` | Refused, except on this computer | `plain_http: true` |
| `HTTP_PROXY` would get a readable token | Refused | `NO_PROXY` |
| The server isn't who it says it is | Its certificate is checked, always | `ca_file`, `ca_folder`, `ca_pem` |
| A server or a proxy repeats the token, a password or a header in its error | Hidden in every message and field | |
| A secret is printed or logged | `[hidden]` | Read the field itself |
| A lease ends while it's used | Renewed after two thirds of its life; what has ended is never given | |
| Somebody opened a wrapped secret first | `vault.was_opened(e)` | |
| Somebody put another one in its place | The path it came from is checked | `unwrap_unchecked` |
| A name with `/`, `..`, or a line break leads to another path | Refused | |
| An answer that never ends, or fills the memory | At most 60 seconds and 32 MB | `timeout_ms`, `max_answer` |
| A wrong password is sent again and again, and locks the account | Once, then only when somebody needs it, with a pause | `rest_ms` |
| A payment or a write is done twice after a cut | Only what is safe is tried again | `safe_to_repeat()` |

Your own types need `#[Sensitive]` on their secret fields: the package can't know which are.

## Making a client

Make one when the program starts. Copies are cheap and share the token.

| Function | Gives |
|---|---|
| `vault.connect()` | A client as Vault's own tools make one: `VAULT_ADDR` and `VAULT_TOKEN`, or the token that `vault login` left in `~/.vault-token`. |
| `vault.connect_with(settings)` | The same with [settings](#settings). What the variables say comes first. |
| `vault.client(address, sign_in, settings)` | One for this server, with this [way to sign in](#signing-in). It reads no variable. |

```
let client = vault.client(
  "https://vault.example.qc.ca:8200",
  vault.app_role(vault.text("orders"), vault.FromFile("/run/secrets/secret-id")),
  vault.Settings(namespace: "montreal")
)
```

It signs in at the first call that needs it. An address can have a path in front of Vault's, and `unix:///run/vault/agent.sock` goes through a socket.

| On a client | |
|---|---|
| `in_namespace("admin/quebec")` | The same in another namespace, with the same token. |
| `with_token(text)`, `without_token()` | The same with another token, or none. |
| `with_retries(policy)` | [Your own way](#trying-again) of trying again. |
| `traced(start, end)` | [Each call reported](#tracing). |
| `token()` | The token that's good now (`vault.Auth`). |
| `close()` | Ends its process, and revokes the token it signed in for, and with it every lease. A token that you gave is left alone. |

### The variables

`connect` reads these. OpenBao's `BAO_...` come before `VAULT_...`.

| Variable | |
|---|---|
| `VAULT_ADDR` | The server. Without it, `https://127.0.0.1:8200`. |
| `VAULT_AGENT_ADDR` | An agent or proxy on this computer, before `VAULT_ADDR`. It has a token of its own, so only `VAULT_TOKEN` is used, when it's there. |
| `VAULT_TOKEN`, `VAULT_NAMESPACE` | |
| `VAULT_CACERT`, `VAULT_CACERT_BYTES`, `VAULT_CAPATH` | Who signed the server's certificate. |
| `VAULT_CLIENT_CERT`, `VAULT_CLIENT_KEY` | This program's own certificate. |
| `VAULT_CLIENT_TIMEOUT` | `60`, `60s`, `2m`, `500ms`. |
| `VAULT_MAX_RETRIES` | Tries after the first. |
| `VAULT_RATE_LIMIT` | `100` calls a second, or `100:200` with 200 at once. |
| `VAULT_DISABLE_REDIRECTS` | |
| `VAULT_HEADERS` | JSON: `{"X-Shop": "montreal"}`. |
| `VAULT_MFA` | One `method:code`. |

Some would make a program less safe, or promise something that isn't done. `connect` fails and says so, instead of ignoring them: `VAULT_SKIP_VERIFY`, `VAULT_SRV_LOOKUP`, `VAULT_TLS_SERVER_NAME`, `VAULT_WRAP_TTL`, `VAULT_PROXY_ADDR`, `VAULT_HTTP_PROXY`.

## Signing in

| Way | For |
|---|---|
| `vault.token(text)` | A token as it is. Nobody renews it. |
| `vault.kept_token(from)` | A token that is renewed, and read again when it ends: Vault's agent keeps one in a file. |
| `vault.no_token()` | An agent that adds its own, health checks. |
| `vault.app_role(role_id, secret_id)` | A program. |
| `vault.app_role_wrapped(role, role_id, token)` | A program whose secret id came [wrapped](#wrapped-answers). |
| `vault.kubernetes(role)` | A pod, with the token that Kubernetes puts in it. |
| `vault.jwt(role, token)` | A token that another system signed: a CI job's, for one. |
| `vault.aws_iam(role, keys)` | An AWS account or role. `keys` is a function: `vault.aws_keys_from_env`, or one that asks the package `aws`. |
| `vault.google_machine(role)`, `vault.google(role, token)` | A machine of Google Cloud; an account, with a token it signed for `vault/ROLE`. |
| `vault.azure_machine(role)` | A machine of Azure, by its managed identity. |
| `vault.own_certificate(role)` | The certificate in the settings. |
| `vault.userpass(user, password)`, `ldap`, `radius`, `okta` | A name and a password. |
| `vault.github(token)` | A personal token of GitHub. |
| `vault.browser(role, show)` | A person, with their browser. `show` gets the page's address. |

What is secret comes from `vault.text("...")`, `vault.FromFile(path)`, `vault.FromEnv(name)` or `vault.FromFunction(make)`, and is read again at each sign-in: Kubernetes and others write a new one now and then.

Each has `.at("another-mount")` for a way that is mounted elsewhere. Some have more:

| | |
|---|---|
| `okta(...).with_code("123456")` | A code of Okta's second factor. It's good for one sign-in, so there's no second. |
| `aws_iam(...).in_region("ca-central-1")` | A region's own server of AWS, instead of the global one. |
| `aws_iam(...).for_server("vault.example.qc.ca")` | The header `X-Vault-AWS-IAM-Server-ID`. |
| `google_machine(role)` | With `account`, another account of the machine. |
| `azure_machine(...).for_resource(...)`, `.as_identity(client_id)` | Another audience; one of several identities. |
| `browser(...).on_port(8250)`, `.within(300_000)` | The port that the browser comes back to; how long the person has. |

```
// A person signs in with their browser.
let client = vault.client(address, vault.browser("staff", fn(page) { print("Open {page}") }), vault.Settings())

// Vault wants a second factor: this gives its code.
let settings = vault.Settings(second_factor: fn(f: vault.Factor) -> String! { ask("Code of {f.name}: ") })
```

**Your own way** is a type that implements `vault.SignIn`. `client.sign_in_at(path, value)` sends the proof and reads the token; `client.signed_in(request)` does it with a request that has more in it. `again` says whether it can be done a second time (yes, when you leave it out), `owns` whether `close()` may revoke the token.

```
type Badge implements vault.SignIn {
  number: String

  fn sign_in(self, door: vault.Client) -> vault.Auth! {
    door.sign_in_at("auth/badges/login", {"number": self.number})
  }
}
```

### The token

One process of the client keeps it. After two thirds of its life it's renewed; when Vault gives no more time, the client signs in again while the old one is still good. Nobody waits for that, and however many processes need it, Vault is asked once. When Vault says that the token has ended (somebody revoked it), the client signs in again and sends the call once more.

A failed sign-in is not repeated in the background when Vault refused it: only when somebody asks, and not before the pause of `rest_ms` is over. When Vault didn't answer, it's asked again, with longer and longer pauses.

`vault.token_ended(e)` says whether a failure means that the token isn't good any more, and there's no way to get another.

## Any path

Paths are as Vault's documentation writes them, without `/v1/`.

| | |
|---|---|
| `client.read(path)` | The secret, as a type of yours. |
| `client.write(path, value)` | Writes any value. Gives a `vault.Answer`. |
| `client.run(path)` | The same for a path that wants nothing. |
| `client.patch(path, value)` | Only the fields of `value`. |
| `client.list(path)` | Names. An empty list isn't a failure. |
| `client.delete(path)` | |
| `client.help(path)` | What Vault says about the path. |
| `client.at(vault.Get, path)` | A request to complete, below. |

Names from outside go through `vault.path`, which refuses those that would lead somewhere else:

```
let path = vault.path('nomad/creds/{role}', {"role": name})   // one part of the path
let menu = vault.path('shop/{+folder}/menu', {"folder": folder})  // may have / in it
```

A request is completed step by step, then sent:

| Step | |
|---|---|
| `json(value)` | A body. What's in it stays out of messages. |
| `open_json(value)` | A body with nothing secret: a message may say which part was wrong. |
| `settings_json(value)`, `open_settings(value)` | The same without the fields that are `none`. |
| `text(body, type)`, `bytes(body, type)` | Any other body. |
| `query(name, value)`, `secret_query(name, value)` | Parameters. |
| `header(name, value)`, `hide(words)` | A header; words that no message may have. |
| `with_path_end(word)` | One fixed word more at the end of the path. |
| `timeout(ms)`, `tries(n)` | Instead of the settings'. |
| `safe_to_repeat()` | Doing it twice does no harm. |
| `from_active()` | Straight to the active server (Vault Enterprise). |

| Then | Gives |
|---|---|
| `send()` | A `vault.Answer`. |
| `read()` | The secret, as a type of yours. |
| `read_whole()` | The whole answer as a type, for paths with nothing around it. |
| `raw_text()` | The answer as it came. |
| `without_secrets(text)` | A text of the answer, without what this request sent. |
| `names()` | A list. |
| `wrapped(seconds)` | A `vault.Wrapped`: [Vault keeps the answer](#wrapped-answers). |
| `keep()`, `keep_and_tell(tell)` | A `vault.Kept`: [always good](#leases). |
| `save(path)` | A file that only this user can read, however large. It's whole, or it isn't there. |

```
type Creds {
  #[Sensitive]
  secret_id: String
}

let nomad: Creds = client.at(vault.Get, vault.path('nomad/creds/{role}', {"role": "deploy"})?)?.timeout(5_000).read()
```

A `vault.Answer` has `status`, `request_id`, `lease_id`, `lease_seconds`, `renewable`, `warnings`, `auth`, `wrapped`, `body` and `came_at`, and `read()`, `data()` (a tree of JSON), `text(name)`, `seconds_left()` and `ended()`.

## Key/value secrets

Version 2, with versions, is `client.kv("secret")`:

```
let kv = client.kv("secret")
let login: Login = kv.read("shop/db")
let first = kv.put("shop/db", login)
let _ = kv.put_if("shop/db", login, first.version)      // Conflict when somebody was quicker

// Reads, changes and writes, and begins again when somebody else wrote in between.
let _ = kv.change("shop/db", fn(old) => old.with("host", jsonvalue.string("db.quebec.example.qc.ca")))
```

| | |
|---|---|
| `read(name)` | As a type of yours. |
| `get(name)`, `get_version(name, n)` | A `vault.Secret`: `data`, `version`, `about`, `text(name)`, `names()`, `read()`. |
| `names_in(name, depth)` | The names in it, without the values (`subkeys`). |
| `list(folder)` | Those that end with `/` have others under them. `""` is the top. |
| `put(name, value)` | A new version, whatever was there. |
| `create(name, value)` | Only when there's nothing. |
| `put_if(name, value, version)` | Only when that's the newest version. |
| `patch(name, value)`, `patch_if(name, value, version)` | Only these fields. |
| `change(name, edit)` | Above. |
| `roll_back(name, version)` | An old version again, as a new one. |
| `delete(name)`, `delete_versions(name, versions)`, `undelete(name, versions)` | Deleted ones can come back. |
| `destroy(name, versions)`, `destroy_all(name)` | These can't. |
| `about(name)` | A `vault.KeyAbout`: its versions, its rules. |
| `set_rules(name, rules)`, `patch_rules(name, rules)` | `vault.KeyRules`: how many versions, whether check-and-set is a must, when versions are deleted, texts of your own. |
| `rules()`, `set_mount_rules(rules)` | The same for the whole mount. |

What was deleted is a `NotFound` for which `vault.is_deleted(e)` is true; `e.fields["deleted"]` says when.

Version 1 is `client.kv1("secret")`, with `get`, `read`, `put`, `delete` and `list`.

## Passwords for databases

Vault makes a password for each program that asks, and it ends by itself.

```
let login = client.database("database").keep("orders")

// Before each new connection: it's always one that works.
let now = login.credentials()
print("{now.username}, for {now.seconds_left()} seconds")
```

| | |
|---|---|
| `creds(role)` | `vault.Credentials`: `username`, `password`, `lease_id`, `renewable`, `ends_at`, `seconds_left()`, `ended()`. |
| `keep(role)`, `keep_and_tell(role, tell)` | The same, [kept good](#leases). |
| `static_creds(role)`, `keep_static(role)`, `rotate_role(role)` | A user that stays, whose password Vault changes. |
| `set_role`, `role`, `roles`, `delete_role` | `vault.DatabaseRole`. |
| `set_static_role`, `static_role`, `static_roles`, `delete_static_role` | `vault.StaticRole`. |
| `set_connection(name, vault.Connection(...))`, `connection`, `connections`, `delete_connection` | A database's server. |
| `rotate_root(name)` | Vault changes the password it uses itself. Nobody knows it any more. |
| `reset(name)`, `reload(plugin)` | Closes connections and opens them again. |

### Leases

`keep()` works for every secret with a lease: `client.at(vault.Get, "rabbitmq/creds/orders")?.keep()`. It gives a `vault.Kept`.

| | |
|---|---|
| `answer()`, `read()`, `credentials()` | What is good now. |
| `renew_now(refused)` | Another one, when the database refused this one. |
| `close()` | Vault takes the secret back now. |

The lease is renewed after two thirds of its life. When Vault gives no more time, a new secret comes while the old one still works, and `keep_and_tell` calls your function with it: time to open new connections. When the token of the client is replaced, its secrets are too, because Vault takes them back with the token. What has ended is never given: when Vault can't be reached and the last password is over, `credentials()` fails.

`client.leases()` is for the rest: `look_up(id)`, `renew(id, seconds)`, `revoke(id)`, `revoke_now(id)`, `revoke_all(prefix)`, `forget_all(prefix)`, `list(prefix)`, `tidy()`. After `revoke`, Vault takes the lease back a moment later; `revoke_now` answers when it's done.

## Transit

Encryption and signatures with keys that never leave Vault.

```
let keys = client.transit("transit")
let hidden = keys.encrypt("cards", "4111 1111 1111 1111".to_bytes())
let card = keys.decrypt("cards", hidden)

// Many in one call, each with its own result.
for one in keys.encrypt_all("cards", ["un".to_bytes(), "deux".to_bytes()])? {
  print(one?)
}
```

| | |
|---|---|
| `encrypt`, `decrypt`, `rewrap` | `rewrap`: under the newest version of the key, without showing the text. |
| `encrypt_with`, `decrypt_with`, `rewrap_with` | With `vault.Around(context:, associated:, key_version:)`. |
| `encrypt_all`, `decrypt_all`, `rewrap_all`, `encrypt_all_with`, `decrypt_all_with` | Batches. The last two take `vault.ToEncrypt` and `vault.ToDecrypt`, `verify_all` takes `vault.ToVerify`. |
| `sign`, `verify`, `sign_with`, `verify_with`, `sign_all`, `verify_all` | `vault.Signing` says the hash, RSA's way, how ECDSA is written. `verify` gives `false` for a wrong signature. |
| `hmac`, `hmac_all`, `verify_hmac`, `cmac` | |
| `data_key(key, 256, vault.Around())` | A key to encrypt with here: `plaintext`, and `ciphertext` to keep beside the data. |
| `hidden_data_key`, `data_key_wrapped`, `open_data_key` | Only the encrypted one; a wrapped one; the key again. |
| `random(count)`, `hash(data, vault.Sha256)` | |
| `create_key(name, vault.NewKey(vault.Ed25519))`, `key`, `keys`, `public_keys` | `vault.KeyType` has every type. |
| `rotate_key`, `change_key(name, vault.KeyChange(...))`, `trim_key`, `delete_key` | |
| `export_key`, `backup_key`, `restore_key` | Only for keys that allow it. |
| `wrapping_key`, `import_key`, `import_version` | A key of your own, encrypted for Vault. |
| `make_keys_when_missing(yes)`, `set_cache_size(count)` | Settings of the mount. |

## Certificates

```
let pki = client.pki("pki")
let one = pki.issue("shop", vault.CertificateRequest("menu.example.qc.ca", ttl: "72h"))
print("{one.serial_number}, for {one.seconds_left()} seconds")
```

| | |
|---|---|
| `issue(role, request)` | A `vault.Certificate` with its key. `chain_pem()` is what a server wants. |
| `sign(role, csr, request)`, `sign_as_it_is(role, csr, ttl)` | For a key that stays with you. The second takes everything from the request: only for who you trust entirely. |
| `revoke(serial)`, `revoke_with_key(certificate, key)` | |
| `certificates()`, `certificate(serial)`, `revoked()` | `certificate` gives a `vault.CertificateInfo`, with `is_revoked()`. |
| `set_role(name, vault.PkiRole(...))`, `role`, `roles`, `delete_role` | `set_role` writes the whole role: what you leave out goes back to Vault's own. |
| `change_role(name, vault.PkiRole(max_ttl: "48h"))` | Changes only what you say. The policy has to allow `patch`. |
| `generate_root(vault.Internal, vault.NewAuthority(...))`, `generate_intermediate`, `sign_intermediate`, `set_signed`, `import_authority` | Authorities. `vault.Shown` gives the key, once. |
| `authority_pem()`, `chain_pem()`, `issuers()`, `issuer(name)`, `set_issuer`, `delete_issuer` | |
| `urls()`, `set_urls(vault.AuthorityUrls(...))`, `rotate_crl()`, `crl_pem()`, `tidy()` | |

## SSH

`client.ssh("ssh")`:

| | |
|---|---|
| `sign(role, public_key, vault.SshRequest(valid_principals: "ana"))` | A certificate for a public key: `signed_key`. |
| `issue(role, "ed25519", 0, request)` | A new key with its certificate. |
| `otp(role, ip, user)`, `verify_otp(password)`, `roles_for(ip)`, `set_any_server(roles)` | Passwords that work once. |
| `create_authority()`, `set_authority(private, public)`, `authority_key()`, `delete_authority()` | |
| `set_role(name, vault.SshRole("ca", ...))`, `role`, `roles`, `delete_role` | |

## TOTP

`client.totp("totp")`: `create(name, vault.NewTotpKey(generate: true, issuer: "Shop", account_name: "ana"))` gives the address and the picture for the phone, `check(name, code)` says whether a code is right, `code(name)` makes one for a key that Vault keeps. `key`, `keys`, `delete`.

## AWS

`client.amazon("aws")`: `creds(role)` and `sts(role, "1h")` give `vault.AmazonKeys`, `keep(role)` keeps them good. `set_role(name, vault.AmazonRole("iam_user", ...))`, `role`, `roles`, `delete_role`, `set_root(vault.AmazonRoot(...))`, `rotate_root()`, `set_lease(lease, longest)`.

## Cubbyhole

`client.cubbyhole()`: a place that only this token sees, and that ends with it. `get`, `read`, `put`, `delete`, `list`.

## Wrapped answers

To give a secret to another program, let Vault keep it, and send a token that opens it once. Who comes second knows that somebody was first.

```
let parcel = client.wrap({"key": "sirop d'érable"}, 300)

// On the other side. The path says what it has to be.
let secret = client.unwrap(parcel.token, "sys/wrapping/wrap") catch e {
  if vault.was_opened(e) {
    print("somebody opened it: change the secret, and find out who")
  }
  return e
}
```

Any answer can be wrapped: `client.at(...)?.wrapped(300)`, `transit.data_key_wrapped`, `tokens.create_wrapped`, `auth.secret_id_wrapped`. `client.look_at_wrapped(token)` says where one comes from without opening it, `client.rewrap(token)` gives it a new token and its whole time again. `client.unwrap_unchecked(token)` doesn't ask where it comes from: only for one that you wrapped yourself.

Opening is never tried again by itself: when the answer is lost on the way, the secret is too.

## Tokens for others

`client.tokens()`:

| | |
|---|---|
| `create(vault.NewToken(policies: ["orders"], ttl: "1h"))` | A child of this client's token: it ends with it. |
| `create_orphan`, `create_with_role(role, new)`, `create_wrapped(new, seconds)` | |
| `myself()`, `look_up(token)`, `look_up_accessor(accessor)` | A `vault.TokenInfo`. |
| `renew(token, seconds)` | |
| `revoke(token)`, `revoke_alone(token)`, `revoke_accessor(accessor)` | `revoke_alone` leaves its children. |
| `accessors()`, `tidy()` | |
| `set_role(name, vault.TokenRole(...))`, `role`, `roles`, `delete_role` | |

## People and groups

`client.identity()`: `set_entity`, `entity`, `entity_by_id`, `entities`, `delete_entity`, `find_entity(alias, accessor)`, `merge(into, from)`; `create_alias`, `alias`, `aliases`, `delete_alias`; `set_group`, `group`, `groups`, `delete_group`, `create_group_alias`, `delete_group_alias`; `signed_token(role)` and `check_token(token)` for Vault's own identity tokens. The types are `vault.Entity`, `vault.Alias` and `vault.Group`.

## Running a Vault

`client.sys()`:

| | |
|---|---|
| `health()`, `is_ready()` | `vault.Health`, with a `vault.State`: `Active`, `Standby`, `Sealed`... A sealed Vault isn't a failure here, it's an answer. |
| `seal_status()`, `unseal(key)`, `reset_unseal()`, `seal()` | |
| `leader()`, `step_down()`, `raft_peers()`, `remove_raft_peer(id)`, `save_snapshot(path)`, `restore_snapshot(bytes)` | |
| `is_initialized()`, `initialize(vault.InitRequest())` | The first keys (`vault.InitKeys`). |
| `mounts()`, `mount(path, vault.TransitEngine, vault.NewMount(""))`, `mount_kv(path, description)`, `mount_info`, `unmount`, `move_mount`, `tuning`, `tune(path, vault.MountTuning(...))` | |
| `auths()`, `enable_auth(path, vault.AppRoleAuth, vault.NewMount(""))`, `disable_auth`, `tune_auth` | |
| `policies(vault.Acl)`, `policy(name)`, `set_policy(name, text)`, `delete_policy`, `policy_of(kind, name)`, `set_policy_of(kind, name, vault.NewPolicy(...))` | |
| `capabilities(path)`, `capabilities_of_token(token, path)` | A list of `vault.Capability`. |
| `audits()`, `enable_audit(path, vault.NewAudit(vault.FileAudit, options: {"file_path": "/var/log/vault.log"}))`, `disable_audit`, `audit_hash(path, text)` | |
| `move_mount_within(from, to, ms)` | Vault moves a mount after it has answered: both wait until it's done, `move_mount` a minute at most. |
| `rotate()`, `start_rekey`, `rekey`, `rekey_status`, `stop_rekey` | Since version 2, Vault wants a token for these. |
| `start_root`, `give_root_key`, `root_generation`, `stop_root`, `decode_root` | A new root token. |
| `set_rate_limit(name, vault.RateLimit(100.0))`, `rate_limit`, `rate_limits`, `delete_rate_limit` | |
| `namespaces()`, `create_namespace(path, texts)`, `delete_namespace` | |
| `plugins(kind)`, `reload_plugin(name)`, `counters(what)`, `metrics()`, `random(count, source)`, `hash(data, hash)`, `read(path)` | `metrics()` is Prometheus' text. |

`client.auth(vault.AppRoleAuth, "approle")` runs a way to sign in: `config`, `set_config`, `role`, `roles`, `set_role`, `delete_role`, `user`, `users`, `set_user`, `create_user(name, password, vault.TokenRules(...))`, `set_password`, `delete_user`, `groups`, `set_group`, `delete_group`. For AppRole: `vault.AppRoleRole` for `set_role`, `role_id`, `set_role_id`, `secret_id(role, vault.SecretIdRequest())`, `secret_id_wrapped(role, request, seconds)`, `set_secret_id`, `secret_ids`, `look_up_secret_id`, `destroy_secret_id`, `destroy_secret_id_accessor`, `tidy_secret_ids`.

### Types and names

What Vault knows by a name is an enum here, so the editor completes it: `vault.Method`, `Engine`, `AuthMethod`, `AuditKind`, `PolicyKind`, `Capability`, `State`, `KeyType`, `HashName`, `RsaSignature`, `Marshaling`, `Exported`, `PkiKeyType`, `KeyPlace`, `SshCertificate`, `TotpAlgorithm`, `WhenBehind`.

What Vault answers is a type: `vault.Mount`, `MountConfig`, `Policy`, `Audit`, `SealStatus`, `Leader`, `RaftPeer`, `Plugin`, `RekeyStatus`, `RootGeneration`, `KeyInfo`, `DataKey`, `Authority`, `CertificateInfo`, `SshSigned`, `SshOtp`, `TotpKey`, `TotpUrl`, `LeaseInfo`, `SecretId`.

To name them in functions of your own, there are also the engines (`vault.Kv`, `Kv1`, `Database`, `Transit`, `Pki`, `Ssh`, `Totp`, `Amazon`, `Cubbyhole`, `Identity`, `Sys`, `AuthMount`, `Tokens`, `Leases`), the ways to sign in (`FixedToken`, `KeptToken`, `NoSignIn`, `AppRole`, `NameAndPassword`, `GithubToken`, `SignedToken`, `OwnCertificate`, `AwsIam` with its `AwsKeys`, `GoogleMachine`, `AzureMachine`, `Browser`), `vault.From` and `vault.Request`.

## Failures

| Kind | |
|---|---|
| `Unauthorized` | The token has ended, the sign-in was refused, or there's no token. |
| `Forbidden` | The policies don't allow it; a redirect to a server that isn't known; a wrapped secret that was opened. |
| `NotFound` | There's nothing there, or this version was deleted. |
| `Conflict` | Another version than you said, a name in use. |
| `Invalid` | Vault doesn't like the request, or this package refused it. |
| `Unavailable` | No answer, sealed, no active server, too many calls. |
| `Failed` | Vault isn't initialized, or the answer makes no sense. |

```
let login: Login = kv.read("shop/laval") catch NotFound {
  Login("guest", "")
} catch Forbidden(e) {
  return Failed("ask for the policy: {e.message}")
}
```

| Field of `e.fields` | |
|---|---|
| `status`, `tries` | Vault's status, how many tries there were. |
| `retry_ms` | How long to wait, when Vault says. |
| `not_done` | `yes`: Vault did nothing, so doing it again is safe. |
| `token` | `ended` |
| `wrapped` | `opened`, `changed` |
| `redirect` | The server that a redirect wanted. |
| `deleted`, `destroyed` | About a deleted version. |

`vault.token_ended(e)`, `vault.was_opened(e)` and `vault.is_deleted(e)` ask for the most usual ones.

## Trying again

Three tries in all, with pauses of 0.5 seconds, then twice as long each time, or as long as `Retry-After` says. What is tried again: failures that can pass (no answer, 5xx, 429, 412), of calls that do no harm twice. Reading, listing, `PUT` and `DELETE` are such calls, and so are the encryptions of transit. A write (`POST`) is repeated only when it never left, or Vault refused before doing anything (429, 503). `safe_to_repeat()` on a request says that it's right for that one.

`client.with_retries(policy)` takes a policy of the package `retry`, with a budget or a breaker.

## Several servers

- **A server that stands by** passes requests on, or redirects to the active one. The second needs `redirect_to`, with the address of each server; behind a load balancer it's the same server and nothing is needed.
- **Reading what you wrote.** After a change, a performance standby may not know it yet. The client remembers how far the cluster was (`X-Vault-Index`), and asks again until the server knows, or lets it forward the call: `when_behind: vault.AskActive`. This is Vault Enterprise; other servers don't mind.
- **`from_active()`** on a request asks the active server.

## Tracing

```
let client = client.traced(
  fn(about) => about.join(" "),
  fn(span, happened) { print("{span}: {happened.join(" ")}") }
)
```

The names are OpenTelemetry's: `http.request.method`, `server.address`, `url.path`, `http.response.status_code`, `error.message`. The path is in it; parameters, bodies and tokens aren't.

## Settings

`vault.Settings(...)`, everything can be left out.

| Setting | Without it | |
|---|---|---|
| `namespace` | the first one | `"admin/quebec"` |
| `plain_http` | `false` | `http://` to another computer, where everybody on the way reads the token |
| `redirects`, `redirect_to` | `1`, none | How many are followed, and to which other servers |
| `timeout_ms`, `connect_timeout_ms` | 60 s, 10 s | One try; so that a server that says nothing doesn't hold the program |
| `tries` | 3 | |
| `first_pause_ms`, `longest_pause_ms`, `all_tries_ms` | 0.5 s, 5 s, 120 s | `all_tries_ms: 0`: no limit |
| `patience_ms` | 30 s | The longest `Retry-After` to accept |
| `max_answer` | 32 MB | What Vault itself accepts at most, so that no answer fills the memory |
| `rate`, `burst` | no limit | Calls a second; how many at once |
| `headers`, `agent` | | For every call; the program's name in Vault's audit log |
| `mfa`, `second_factor` | | `"method:code"` for every call; the code for a sign-in |
| `read_your_writes`, `when_behind` | `true`, `AskAgain` | [Several servers](#several-servers) |
| `renew_seconds` | as Vault decides | How long to ask for at each renewal |
| `token_limit_ms` | 60 s | A sign-in, with every request it takes |
| `rest_ms`, `longest_rest_ms` | 1 s, 30 s | After a failed sign-in: everybody gets the same failure meanwhile, so nobody locks the account |
| `doubt_ms` | 10 s | Older Vaults say 403 for a token that ended and for a path that isn't allowed. The token is looked up to know, at most this often |
| `revoke_on_close` | `true` | `close()` revokes the token |
| `max_file` | 1 MB | The largest file with a token or a certificate |
| `ca_file`, `ca_folder`, `ca_pem` | the system's | Who signed the server's certificate |
| `certificate`, `certificate_key` | | This program's own, as files |

## Limits

- **Not tried against a real server**, as said above.
- **Certificates are always checked.** There's no setting for less: a private authority goes in `ca_file`. The address needs the name that the certificate has.
- **No sign-in with Kerberos, OCI, AliCloud or Cloud Foundry.** A [type of your own](#signing-in) can add them.
- **Through `client.at`, without a function of their own**: KMIP, transform and key management, Consul, Nomad, RabbitMQ, Terraform and Kubernetes engines, ACME, replication, registering plugins, Raft's autopilot and automatic snapshots, CORS, the messages of Vault's page, setting up second factors, usage reports.
- **Not possible yet**: following Vault's log (`sys/monitor`) and its events, which are answers without an end.
- **One code of a second factor** (`mfa`) for each call.
- **`HTTP_PROXY` with an `http://` address on this computer** needs `NO_PROXY=127.0.0.1`: otherwise the proxy would get the token.
- **A new mount of key/value version 2 needs a moment** until it takes writes; Vault says so with an `Invalid`.
- **Secrets are in the program's memory** as any other text. They aren't wiped from it.

## Speed

`bench/run.sh` does the same work with this package, HashiCorp's `vault/api` 1.23.0 for Go and `vaultrs` 0.7.4 for Rust. They call one pretend server on the same computer (a Go program) and take turns, five runs each. Microseconds, the best and (the middle) one; "tuned" is built with `--unchecked`. On a MacBook M1 with 16 GB, macOS, December 2026, while other programs were working too (a load of 6.6 to 9.8):

| microseconds each | vault | vault (tuned) | Go | Rust |
|---|---|---|---|---|
| Read a secret into a type | 53.6 (57.9) | **49.7 (52.4)** | 75.3 (80.2) | 70.8 (79.1) |
| Write a secret | 51.1 (52.7) | **50.6 (52.1)** | 74.8 (76.5) | 76.8 (83.5) |
| A secret that isn't there | 51.2 (52.7) | **50.4 (52.0)** | 62.5 (69.0) | 73.7 (80.6) |
| Read a secret, 32 at a time | 13.1 (13.5) | **13.0 (13.2)** | 23.2 (24.4) | 14.9 (16.0) |
| A list of 1,000 names | 86.9 (90.6) | **80.5 (89.4)** | 175 (177) | 113 (129) |
| Encrypt 1,000 texts in one call | 2,212 (**2,237**) | **2,170** (2,269) | 2,587 (2,737) | |

- Most of a small call is the network and the pretend server, the same for all. A real Vault takes longer than this server for each call, so the difference is smaller there.
- `--unchecked` changes little: the time is in the network, not in loops. Differences of a few percent between the first two columns are noise.
- Go's library gives a map, which goes by way of JSON again to become a type. `vaultrs` has no batches for transit.

## Tests

`./test.sh` runs them, at 100% coverage. They talk to pretend servers, and whatever would reach the network goes to a proxy where nobody listens.

For a real Vault or OpenBao, one for tests:

```sh
VAULT_TEST_ADDR=http://127.0.0.1:8200 VAULT_TEST_TOKEN=... binx test interop
```

It mounts engines with names of its own and unmounts them at the end. Without the variable it skips everything, and says "skipped" for each.

`examples/` has four programs that run without a Vault: `shop.bx` (key/value), `orders.bx` (AppRole and a database's password), `cards.bx` (transit), `parcel.bx` (wrapping).

## License

[Apache License 2.0](LICENSE)
