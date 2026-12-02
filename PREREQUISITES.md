# Prerequisites

This guide explains the setup requirements for aga accounting tool.

## Required

- **Go 1.27+** to build aga: `go build -o aga .` (`go build -o aga.exe .` on Windows),
  or a release archive ([README.md](README.md#download-a-release))
- **git** for `aga books` (the books are a git repository); on Windows Git for Windows,
  `winget install Git.Git`
- **on Windows, PowerShell 7** is recommended (`winget install Microsoft.PowerShell`): Windows
  PowerShell 5.1 works, but writes UTF-16 with `>` and re-encodes text piped between programs
  ([README.md](README.md#windows))

```bash
go build -o aga .
mkdir ~/books && cd ~/books
aga next                # shows how to create the books, with the commands to type
```

## Optional tools

- **xmllint** for `aga fa xml --validate` and `aga books jpk-ewp --validate`,
  which check the XML against the official schemas offline. macOS ships it; on
  Debian/Ubuntu install `libxml2-utils`. Windows has none: take MSYS2's libxml2 and put its
  `bin` on PATH, in PowerShell:

  ```powershell
  winget install MSYS2.MSYS2
  C:\msys64\usr\bin\bash.exe -lc "pacman -S --noconfirm mingw-w64-ucrt-x86_64-libxml2"
  [Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ';C:\msys64\ucrt64\bin', 'User')
  ```

  then open a new terminal (`xmllint --version`). On Windows on ARM the native package is
  `mingw-w64-clang-aarch64-libxml2`, in `C:\msys64\clangarm64\bin`. Without xmllint,
  `--validate` fails; the commands without the flag still work
- **python3** for the renderers in `scripts/` (`render-invoice.py`,
  `render-register.py`; standard library only) and the PDF parsers (`pypdf`); on Windows
  run them with the Python launcher, `py scripts\render-invoice.py`
- **a KSeF token or certificate** for `aga invoice issue`, `invoice fetch` and
  the `ksef` commands, from the KSeF taxpayer application with the permissions to
  issue and read invoices; store it in each books directory with
  `aga ksef config` (`--env test` for trial books)

## Next Steps

- [README.md](README.md) for the commands
- [docs/BOOKS.md](docs/BOOKS.md) for the books workflow and the tax rules aga assumes
