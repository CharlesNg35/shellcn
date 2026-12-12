FROM alpine:3.20
RUN apk add --no-cache xrdp xorgxrdp xorg-server xterm twm font-dejavu openssl \
    && adduser -D -s /bin/sh tester && echo 'tester:tester-pass' | chpasswd \
    && printf '#!/bin/sh\nxterm -geometry 100x30+40+40 -e sh -c "echo live-rdp-desktop; exec sh" &\nexec twm\n' > /etc/xrdp/startwm.sh \
    && chmod 755 /etc/xrdp/startwm.sh
COPY --chmod=755 start.sh /start.sh
EXPOSE 3389
CMD ["/start.sh"]
