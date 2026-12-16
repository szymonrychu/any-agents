# The binary is built outside (go build, per platform) and copied in: each
# per-platform build context holds only <os>/<arch>/any-agents, so nothing runs here.
ARG DISTROLESS=gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

FROM ${DISTROLESS}
ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/any-agents /any-agents
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/any-agents"]
CMD ["serve"]
