# The Wi-Fi station

It joins one WPA2 network and stays joined, for a computer that has no other programs. No packages from outside, only Go's own library.

| File | What it does |
| --- | --- |
| `keys.go` | the part that strangers can talk to: which network fits, and the exchange of keys. It knows nothing about the kernel, so it is tested everywhere |
| `wrap.go` | wraps a key, for the tests and the pretended router |
| `netlink_linux.go` | the way to the kernel's Wi-Fi |
| `station_linux.go` | looks for the network, joins, comes back when the link breaks |
| `router_linux.go`, `try/` | a pretended router, for tests only |

What it refuses: TKIP, WEP, open networks, WPA3 only, networks whose security is not the one they announced, messages that were changed or come twice, and setting the same key again (the KRACK attack).

```sh
go test ./...                          # published values of the standard, forged messages
go test -fuzz FuzzMessages -fuzztime 1m
../tools/wifi-test.sh                  # two simulated radios in a virtual computer
../tools/wifi-home-test.sh             # a whole BytesOS without a cable
```

How BytesOS uses it: [the plug](../docs/plug.md#its-own-wi-fi).
