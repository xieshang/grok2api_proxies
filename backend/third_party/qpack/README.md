# third_party/qpack — dual-API compatibility shim

## Why
grok2api simultaneously depends on:
- `github.com/bogdanfinn/tls-client` → `github.com/quic-go/quic-go` (≥0.59) → **qpack v0.6** API
  (`NewDecoder()`, `Decode(p) DecodeFunc`)
- `github.com/sagernet/sing-box` → `github.com/sagernet/quic-go` → **qpack v0.5** API
  (`NewDecoder(emitFunc)`, `DecodeFull`, `Write`, `Close`)

Go modules can only select one version of `github.com/quic-go/qpack`. The two APIs are incompatible, so a single upstream version cannot satisfy both.

## What
Local package at module path `github.com/quic-go/qpack` that implements **both** call styles:
- Variadic `NewDecoder(emitFunc ...func(HeaderField))` accepts 0-arg (v0.6) and 1-arg (v0.5)
- `Decode` (v0.6) + `DecodeFull` / `Write` / `Close` (v0.5)
- Encoder / static table / varint from qpack v0.5.1

## Wire-up
In `backend/go.mod`:
```
replace github.com/quic-go/qpack => ./third_party/qpack
```

Build tags stay aligned with easy-proxies:
```
with_clash_api with_utls with_quic
```

## License
Based on [quic-go/qpack](https://github.com/quic-go/qpack) (MIT). See `LICENSE.md`.
