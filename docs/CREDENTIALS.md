# Credentials Storage

aga securely stores sensitive credentials using OS-native keychain services.

## Security

By default, aga stores credentials in:
- **macOS**: Keychain Access
- **Windows**: Windows Credential Manager
- **Linux**: Secret Service API (via D-Bus)

This means your credentials are:
- ✅ Encrypted at rest
- ✅ Protected by OS security mechanisms
- ✅ Not accessible to other users
- ✅ Integrated with system authentication

## What is Stored

aga stores the **KSeF credentials of each books directory**: the token and the way to log in
in one entry, and a KSeF certificate with its private key (decrypted, PKCS#8 PEM) in two more.
An entry holds at most 2560 bytes (Windows Credential Manager takes no more, and macOS's
`security` command not much more), so a longer value, such as a 4096-bit RSA key of about
3.2 KB, is split: its entry then holds only `aga-chunks:<n>`, and the parts are the entries
`<entry>#1` to `<entry>#<n>`. The entries are named with the books' credentials id, which
`aga ksef config` makes and keeps in `config.json` of the books, with the KSeF environment:

```json
"ksef": {"environment": "prod", "credentials": "3f9c2e7a1b4d8c06"}
```

For books kept next to another program that issues your invoices, the block also says that the
access only reads (`aga ksef config --read-only`, see docs/BOOKS.md, Books next to another
program):

```json
"ksef": {"environment": "prod", "credentials": "3f9c2e7a1b4d8c06", "read_only": true}
```

A token with only the permission to read invoices (`InvoiceRead`) is enough for such books, and
KSeF refuses a send with it. At the switch, store a token that can issue (`aga ksef config --token
…` without `--read-only`): that turns issuing on, and the read-only token can be revoked in the
Aplikacja Podatnika KSeF.

The NIP and the environment are the books' own and are not stored with the credentials. Nothing
secret goes into the books: `config.json` is committed, the keychain entries are not. Moving or
cloning the books keeps the id, and so their credentials on this machine; on another machine
`aga next` asks you to store them there. Changing the books' environment with `--env` gives
them a new id, since a token or certificate belongs to one environment.

## Debug Mode (Insecure File Storage)

For debugging purposes, you can use insecure file-based storage:

```bash
export AGA_INSECURE_STORAGE=true
aga ksef config --token your-token
```

⚠️ **Warning**: In this mode, credentials are stored as plain JSON files in the `.credentials/`
directory of the books, which the books' `.gitignore` (`/.credentials/`) leaves out of git, so
they never reach a commit or a remote. `books init` writes that `.gitignore`; for older books
`aga ksef config` adds the line and commits it before the first secret is written. This is
**NOT SECURE** and should only be used for:
- Development and debugging
- CI/CD environments where keychain is not available
- Testing

Files created in debug mode, in the books whose id is `<id>`:
- `.credentials/ksef_credentials.<id>.cred` - the token and the way to log in
- `.credentials/ksef_certificate.<id>.cred` and `ksef_private_key.<id>.cred` - the KSeF
  certificate and its key, when one is stored

A clone of the books has no `.credentials/`: run `aga ksef config` in it again. Files an older
version wrote in `~/.config/aga/` are not read or moved; store the credentials again with the
variable set and delete that directory.

## Credentials of Older Versions

Older versions kept one global set of KSeF credentials (entries `ksef_credentials`,
`ksef_certificate` and `ksef_private_key` without an id, or a `~/.config/aga/ksef_credentials.json`
file). aga no longer reads them and does not migrate them: run `aga ksef config` in each books
directory, then delete the old entries as below.

## Viewing Stored Credentials

`aga ksef config` in the books shows their configuration, the token masked, and where it is
kept.

### macOS - Keychain Access

1. Open "Keychain Access" app
2. Search for "aga"
3. You'll see entries like `aga - ksef_credentials.3f9c2e7a1b4d8c06`

### Windows - Credential Manager

1. Open Control Panel → Credential Manager
2. Look under "Generic Credentials"
3. Find entries starting with "aga"

Credential Manager comes with a password logon: an ssh login with a key has none, and aga
stops with "this session has no Windows Credential Manager". Run aga at the desktop or after an
ssh login with a password, or set `AGA_INSECURE_STORAGE=true`
([Debug Mode](#debug-mode-insecure-file-storage)) to keep the credentials in plain files.

### Linux - Secret Tool

```bash
secret-tool search service aga
```

## Deleting Credentials

Take the id from `config.json` of the books (`ksef.credentials`), or use the bare names for the
global entries of older versions. A split entry (`aga-chunks:<n>`, usually the private key of a
4096-bit certificate) also has its parts `#1` to `#<n>` to delete, for example
`ksef_private_key.<id>#1` and `ksef_private_key.<id>#2`.

**macOS:**
```bash
security delete-generic-password -s aga -a ksef_credentials.<id>
security delete-generic-password -s aga -a ksef_certificate.<id>
security delete-generic-password -s aga -a ksef_private_key.<id>
# the global entries of older versions
security delete-generic-password -s aga -a ksef_credentials
security delete-generic-password -s aga -a ksef_certificate
security delete-generic-password -s aga -a ksef_private_key
```

**Linux:**
```bash
secret-tool clear service aga account ksef_credentials.<id>
secret-tool clear service aga account ksef_certificate.<id>
secret-tool clear service aga account ksef_private_key.<id>
```

**Windows PowerShell:**
```powershell
cmdkey /delete:aga:ksef_credentials.<id>
cmdkey /delete:aga:ksef_certificate.<id>
cmdkey /delete:aga:ksef_private_key.<id>
cmdkey /delete:aga:ksef_private_key.<id>#1   # the parts of a split key
cmdkey /delete:aga:ksef_private_key.<id>#2
```

## Troubleshooting

### "Failed to save credential to keychain"

**Possible causes:**
- Keychain is locked (macOS)
- Secret Service is not available (Linux)
- Permission denied

**Solutions:**

**macOS:**
```bash
# Unlock keychain
security unlock-keychain ~/Library/Keychains/login.keychain-db
```

**Linux:**
```bash
# Install and start secret service
sudo apt-get install gnome-keyring  # Debian/Ubuntu
# or
sudo yum install gnome-keyring      # RHEL/CentOS

# Start service
gnome-keyring-daemon --start
```

**Workaround - Use debug mode:**
```bash
export AGA_INSECURE_STORAGE=true
aga ksef config --token your-token
```

### "no KSeF credentials for the books in …"

The books have no credentials on this machine: they were never stored, were deleted, the books
came from another machine, or their environment changed.

**Solution:** in those books
```bash
aga ksef config --token your-token        # add --env test for trial books
```

## Environment Variables

- `AGA_INSECURE_STORAGE=true` - Use file-based storage instead of keychain (insecure, for debugging)

## Security Best Practices

1. ✅ **Use default keychain storage** - Don't set `AGA_INSECURE_STORAGE` unless absolutely necessary
2. ✅ **Rotate tokens regularly** - Update your KSeF API tokens periodically
3. ✅ **Lock your computer** - Keychain is only as secure as your computer's lock screen
4. ❌ **Don't share credentials files** - Never copy the books' `.credentials/` to other machines
5. ❌ **Don't commit credentials** - Keep `/.credentials/` in the books' `.gitignore`, as aga writes it

## Technical Details

### Storage Interface

aga uses a storage interface with two implementations:

```go
type Storage interface {
    Save(key string, value string) error
    Load(key string) (string, error)
    Delete(key string) error
    Exists(key string) bool
}
```

- `KeychainStorage` - Uses `github.com/zalando/go-keyring`
- `FileStorage` - Uses JSON files (debug mode only)

### Data Format

The credentials entry is a JSON string:

```json
{
  "token": "your-api-token",
  "auth": "certificate"
}
```

`auth` (`token` or `certificate`) is present only when chosen with `--auth`; without it aga logs
in with the certificate when one is stored. Storing a new token or certificate goes back to that
default. The certificate and the key are stored as PEM text.

In file storage mode, they are wrapped:

```json
{
  "value": "{\"token\":\"your-api-token\"}"
}
```

### Credential Keys

For books whose `config.json` names the credentials id `<id>` (16 hex digits):

- `ksef_credentials.<id>` - the token and the way to log in
- `ksef_certificate.<id>` - the KSeF certificate, PEM (when one is stored)
- `ksef_private_key.<id>` - its private key, decrypted PKCS#8 PEM (when one is stored)
