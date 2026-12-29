# Starlark

The language in which small programs for BytesOS are written. This is the source of [go.starlark.net](https://github.com/google/starlark-go), version v0.0.0-20261221180255-43101ead1d42, under its own [license](LICENSE). Only the parts that BytesOS needs are here. One file was changed: `starlark/int_generic.go` is used on every kind of computer, and `int_posix64.go` is left out.
