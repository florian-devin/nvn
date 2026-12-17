# The X server of the helper check and the window smoke tests: it runs in a
# container of its own and shares only its socket directory
# (/tmp/.X11-unix), so that the container of the runtime gets no X11 or
# fontconfig library from the test set-up (specs/quality/testing.md).
# xdotool types in the window, xprop reads its properties; tcpdump captures the packets of the smoke
# container from a container that shares its network namespace.
FROM docker.io/rockylinux/rockylinux:8.10@sha256:e8a49c5403b687db05d4d67333fa45808fbe74f36e683cec7abb1f7d0f2338c6
RUN dnf -y --nobest install xorg-x11-server-Xvfb xorg-x11-utils tcpdump epel-release && \
    dnf -y --nobest install xdotool && dnf clean all
