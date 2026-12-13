#!/bin/sh
set -eu
export DISPLAY=:0
rm -f /tmp/.X0-lock /tmp/.X11-unix/X0
Xvfb :0 -screen 0 1280x800x24 -nolisten tcp &
until [ -e /tmp/.X11-unix/X0 ]; do sleep 0.2; done
twm &
xterm -geometry 100x30+40+40 -title live-desktop -e sh -c 'echo live-vnc-desktop; exec sh' &
exec x11vnc -display :0 -forever -shared -rfbport 5900 -rfbauth /etc/vnc/passwd -quiet
