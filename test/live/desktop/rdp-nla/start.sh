#!/bin/sh
set -eu
export DISPLAY=:0
rm -f /tmp/.X0-lock /tmp/.X11-unix/X0
Xvfb :0 -screen 0 1280x800x24 -nolisten tcp &
until [ -e /tmp/.X11-unix/X0 ]; do sleep 0.2; done
twm &
xterm -geometry 100x30+40+40 -title live-nla -e sh -c 'echo live-rdp-nla-desktop; exec bash' &
mkdir -p /etc/winpr
winpr-hash -u tester -p tester-pass -f sam > /etc/winpr/SAM
exec freerdp-shadow-cli /port:3389 /sec:nla /sam-file:/etc/winpr/SAM
