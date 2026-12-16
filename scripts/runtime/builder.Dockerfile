# Build container of the embedded window's runtime (REQ-CLI-014): Rocky
# Linux 8, so that every bundled library and the helpers need no glibc
# symbol version newer than 2.28. The libraries copied into the runtime
# come from the packages installed here. Built on a native runner of each
# architecture.
# Pinned by digest (multi-architecture index). Packages come from the
# Rocky Linux 8.10 repositories at build time; their exact versions are
# recorded in the runtime's THIRD_PARTY_NOTICES.md and BUILDINFO.
FROM docker.io/rockylinux/rockylinux:8.10@sha256:e8a49c5403b687db05d4d67333fa45808fbe74f36e683cec7abb1f7d0f2338c6

# --nobest: the BaseOS and AppStream mirrors are not always in step (an
# AppStream gcc can need a BaseOS libgcc that is not published yet); dnf
# then takes the newest set that installs together instead of failing.
RUN dnf -y install epel-release dnf-plugins-core \
 && dnf config-manager --set-enabled powertools \
 && dnf -y --nobest upgrade \
 && dnf -y --nobest install \
      bzip2 tar xz findutils file binutils patchelf gcc make \
      nss nss-util nss-softokn nss-softokn-freebl nspr p11-kit-trust \
      glib2 dbus-libs atk at-spi2-atk at-spi2-core \
      libX11 libX11-xcb libXcomposite libXdamage libXext libXfixes libXrandr libXrender \
      libXi libXtst libxshmfence libxcb libxkbcommon libdrm mesa-libgbm \
      libwayland-client libwayland-server libwayland-cursor libwayland-egl \
      expat alsa-lib cups-libs fontconfig freetype pango cairo \
      libstdc++ libgcc vulkan-loader \
      dejavu-sans-fonts dejavu-sans-mono-fonts \
 && dnf clean all
