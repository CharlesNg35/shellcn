FROM alpine:3.20
RUN apk add --no-cache xrdp xorgxrdp xorg-server xterm twm font-dejavu openssl xclip \
    && adduser -D -s /bin/sh tester && echo 'tester:tester-pass' | chpasswd \
    && printf '#!/bin/sh\nxterm -geometry 100x30+40+40 -e sh -c "echo live-rdp-desktop; exec sh" &\nexec twm\n' > /etc/xrdp/startwm.sh \
    && chmod 755 /etc/xrdp/startwm.sh \
    && printf '#!/bin/sh\necho "$PWD" > /tmp/live-start-program\nexec xterm -geometry 100x30+0+0 -e sh -c "echo live-start-program; exec sh"\n' > /usr/local/bin/live-start-program \
    && chmod 755 /usr/local/bin/live-start-program
COPY --chmod=755 start.sh /start.sh
EXPOSE 3389
CMD ["/start.sh"]
