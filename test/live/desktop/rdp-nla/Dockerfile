FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends freerdp2-shadow-x11 winpr-utils xvfb xterm twm fonts-dejavu-core netcat-openbsd \
    && rm -rf /var/lib/apt/lists/*
COPY --chmod=755 start.sh /start.sh
EXPOSE 3389
CMD ["/start.sh"]
