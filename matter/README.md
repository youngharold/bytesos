<!-- SPDX-License-Identifier: GPL-2.0-only -->
# matter

Switches lamps and plugs in the house over the local network, without the cloud of a company. It speaks Matter, the
common language of newer lamps, over Wi-Fi and Ethernet. It is written for BytesOS from the standard library alone and is
**not certified**.

## How a lamp is shared

The lamp stays in the app it is in. That app has a page to share it with one more app and shows a code of 11 digits; it is
valid for some minutes. `Join` takes the code. From then on both can switch the lamp, and neither sees the other's keys.

    f, _ := matter.NewFabric()          // once per household; store it as JSON where nobody else can read it
    c, err := matter.Open(f)
    dev, err := c.Join(ctx, "3497-011-2332")   // store dev as well
    lights, err := c.Lights(ctx, dev)   // a bridge has many, each with its name
    err = c.Switch(ctx, lights[0], true)
    err = c.Dim(ctx, lights[0], 40)     // percent; 0 is off
    light, err := c.State(ctx, lights[0])
    err = c.Leave(ctx, dev)             // removes only this controller

An error is one plain sentence for the screen (`ErrCode`, `ErrNotFound`, ... to compare with); `matter.Reason(err)` adds the
technical part for a log. If joining fails on the way, the lamp is told to forget it; if it cannot be told, it forgets by
itself after two minutes. If the lamp had already done the last step, it stays a member; `Join` with a new code then takes it
over under its old number (`Node`), as it does with a lamp that could not be reached for `Leave`. `ErrForgotten` means that the
lamp no longer knows this controller, also from `Leave`; after every other error of `Leave` it may still be a member.

A lamp that was without power has forgotten its session and does not say so. After 2.5 seconds without an answer a new one is
made, so give `Switch` about 8 seconds. On, off and brightness may reach the lamp twice; `Toggle` never does.

`mdns` is a package of its own that finds any kind of device by its service name.

**What hangs on a switch.** `Plug` is true for plugs and for switches in the wall or at a cable: a boiler or a pump can hang on
them, so do not switch them together with the lamps. A relay that calls itself an ordinary lamp (type 0x0100) cannot
be told from one; only the person knows what hangs there.

## What stays in the house

There is no account and no server. Packets go only to private addresses (10/8, 172.16/12, 192.168/16, fc00::/7), link-local
ones, and those in the networks of this computer's own interfaces; an announcement that names another address is ignored. That
is a little wider than the house: a private address can also lead through a VPN or into a network behind the router, and whoever
is in the local network can announce one. Such a stranger gets the first message of a contact, which holds no keys and no codes,
and cannot pass as a lamp that has joined. The keys are in `Fabric`, which prints as "not shown"; only JSON writes them out.
Whoever has them can switch everything that has joined.

## What is not checked

The maker. A device says who made it and shows certificates; this package keeps them (`MakerCertificates`) but does not
compare them with a list of makers. So `MakerChecked` is always false, and a screen should not say more than "the device says".

## What is tested, and how

Against published values, byte for byte: setup codes (11 digits, 21 digits, QR), TLV tags, AES-CCM (RFC 3610 and
connectedhomeip), SPAKE2+ (RFC 9383, and the earlier draft that Matter uses), passcode to w0 and L, pairing context, session
keys, group key, compressed fabric id, destination id, names in the network, packet headers, one recorded encrypted packet in
each direction, one recorded read request and report, 41 certificates in both forms or with their signature (from
connectedhomeip, the standard and several makers' controllers), the keys, signatures and hidden parts of recorded second and
third CASE messages, and two mDNS packets recorded from real devices. Each test names its source.

Only against our own pretended lamp (`lamp_test.go`), which shares our reading of the standard: the order of the steps of
joining, commands and their fields, the fail-safe, lists that come in pieces, bridges, repeated and lost packets, a wrong code,
devices that stop in the middle, are full, busy or without power, impostors, taking over an old membership, and removal in
another app. The numbers of clusters and commands were compared with the published cluster lists; that a device drops its
sessions silently, and the one made with a code after the last step, was read in the source of connectedhomeip.

**No real lamp has been switched yet.** Sending to the multicast groups of a real network has not been tried either; the tests
stay inside the computer.

## What is missing

- Bluetooth and Thread radio: a new lamp must first be put into some other app. Lamps with Thread need the border router of
  that app, and the way to it is not built yet, see [lights](../docs/lights.md).
- After a restart of the program a lamp that was removed in another app looks like one without power (`ErrNoAnswer`), because it
  announces itself no more and its last address is not stored.
- Resumed sessions, subscriptions, groups, colours, sensors. State is read when asked for.
- The country setting of the device is not touched, since the first app has made it.
- There is no maker number of our own; the number 0xFFF1, which is kept free for tests, stands in the lists of the device.

Run the tests with `go vet ./... && go test -race ./...` in this folder.
