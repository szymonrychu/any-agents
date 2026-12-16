# The binary is built outside (go build, per platform) and copied in: each
# per-platform build context holds only <os>/<arch>/any-agents, so nothing runs here.
# The base is git with git-remote-https and CA certificates, for the push gate
# (internal/gitgate needs git 2.45 or newer), and little else.
ARG BASE=cgr.dev/chainguard/git:latest@sha256:4246e9df383bf55531524a9f483a65b245e7ab19c7468e49f913d1922356866d

FROM ${BASE}
ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/any-agents /any-agents
# A number, so that Kubernetes can tell that it is not root. The root file system
# can be read-only: only /tmp and the data directory of the gate are written.
USER 65532:65532
WORKDIR /
EXPOSE 8080
ENTRYPOINT ["/any-agents"]
CMD ["serve"]
