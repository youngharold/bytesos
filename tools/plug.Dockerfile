# What build-plug.sh and plug-test.sh need. The start files and the kernel are
# the signed ones of Debian for ordinary computers, whatever this runs on.
FROM debian:trixie
RUN dpkg --add-architecture amd64 && apt-get update && apt-get install -y --no-install-recommends \
    cpio dosfstools grub-common kmod mtools ovmf python3 qemu-system-x86 seabios xz-utils && \
    mkdir /pc && cd /tmp && \
    k=$(apt-cache depends linux-image-amd64:amd64 | sed -n 's/.*Depends: \(linux-image-[^ :]*\).*/\1/p' | head -1) && \
    apt-get download shim-signed:amd64 shim-helpers-amd64-signed:amd64 grub-efi-amd64-signed:amd64 grub-pc-bin:amd64 "$k:amd64" && \
    for d in *.deb; do dpkg-deb -x "$d" /pc; done && rm -rf *.deb /var/lib/apt/lists/*
