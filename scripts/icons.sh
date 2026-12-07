#!/bin/sh
# Erzeugt alle PNG-Logografiken aus den Vektorquellen in web/ und kopiert sie für den
# Vite-Dev-Server nach frontend/public/.
#
#   docker run --rm -v "$PWD:/src" -w /src alpine:3.25 sh scripts/icons.sh
#
# Quellen (von Hand gepflegt):
#   web/icon.svg           Icon mit gerundeten Ecken (Browser, Teilen-Vorschau, PWA „any“)
#   web/icon-maskable.svg  vollflächig ohne Rundung (Android „maskable“, iOS-Homescreen)
#   web/favicon.svg        dickere Striche für 16–32 px
#   web/logo.svg, web/logo-dark.svg  Wortmarke (nur SVG)
set -eu

command -v rsvg-convert >/dev/null || apk add --no-cache rsvg-convert >/dev/null

render() { # quelle größe ziel
	rsvg-convert -w "$2" -h "$2" -o "web/$3" "web/$1"
	echo "web/$3 (${2}px)"
}

render favicon.svg        32  favicon-32.png
render icon.svg           192 icon-192.png
render icon.svg           512 icon-512.png
render icon-maskable.svg  192 icon-maskable-192.png
render icon-maskable.svg  512 icon-maskable-512.png
# iOS rundet selbst und füllt transparente Ecken schwarz – daher die vollflächige Variante.
render icon-maskable.svg  180 apple-touch-icon.png

for f in icon.svg icon-maskable.svg favicon.svg logo.svg logo-dark.svg \
	favicon-32.png icon-192.png icon-512.png icon-maskable-192.png icon-maskable-512.png apple-touch-icon.png; do
	cp "web/$f" "frontend/public/$f"
done
echo "nach frontend/public/ kopiert"
