FROM alpine:3.20
RUN apk add --no-cache xvfb x11vnc xterm twm font-dejavu xclip \
    && mkdir -p /etc/vnc && x11vnc -storepasswd vnc-pass /etc/vnc/passwd
COPY --chmod=755 start.sh /start.sh
EXPOSE 5900
CMD ["/start.sh"]
