#!/usr/bin/env bash
# Regenerate the synthetic seed media (abstract placeholder images and clips).
# Everything here is generated locally with ImageMagick + ffmpeg: no stock
# photos, no third-party footage, no real people. Output: seed/media/.
set -euo pipefail
cd "$(dirname "$0")/../seed/media"
W=1200; H=800
convert -size ${W}x480 gradient:'#ffb36b'-'#ff7a9a' \( -size ${W}x320 plasma:'#2f5d3a'-'#6b8f3a' -blur 0x6 \) -append \
  -fill '#ffe7a8' -draw "circle 820,430 820,360" raba-paikesetous.jpg
convert -size ${W}x420 gradient:'#9fd3ff'-'#e8f4ff' \( -size ${W}x380 gradient:'#1f5fa8'-'#0b2f5c' \) -append \
  -fill '#ffffff' -draw "ellipse 300,140 90,26 0,360" -draw "ellipse 380,120 70,22 0,360" \
  -fill '#f4e3b5' -draw "polygon 0,800 0,640 380,700 700,800" saaremaa-rand.jpg
args=()
for i in $(seq 0 11); do x=$((i*110+20)); h=$((300+(i*53)%220)); args+=(-draw "polygon $x,800 $((x+60)),$((800-h)) $((x+120)),800"); done
convert -size ${W}x${H} gradient:'#cfe8d2'-'#5f8f6a' -fill '#2e5a3a' "${args[@]}" rabamatk-mets.jpg
args=()
for i in 1 2 3 4 5; do args+=(-draw "line 0,$((i*150)) 1200,$((i*150-260))"); done
convert -size ${W}x${H} xc:'#c4553a' -stroke '#ffffff' -strokewidth 8 "${args[@]}" -fill '#ffd166' -stroke none -draw "circle 1000,140 1000,80" jooksurada.jpg
convert -size ${W}x${H} xc:'#f6efe6' -fill '#e7c79a' -draw "circle 600,420 600,140" -fill '#c98c4b' -draw "circle 600,420 600,250" \
  -fill '#f6efe6' -draw "circle 600,420 600,330" -fill '#ffffff' -draw "circle 470,300 470,285" -draw "circle 740,330 740,316" sunnipaeva-kringel.jpg
convert -size ${W}x${H} gradient:'#dfe9f5'-'#ffffff' -fill '#9fb7d1' -draw "polygon 0,560 300,380 520,520 800,340 1200,560 1200,800 0,800" \
  -fill '#ffffff' -draw "polygon 0,650 1200,600 1200,800 0,800" talvine-pirita.jpg
convert -size ${W}x${H} gradient:'#bfe3ff'-'#8cc06a' -fill '#7a7a7a' -draw "rectangle 590,300 610,700" -fill '#d9d9d9' -draw "ellipse 600,330 120,28 0,360" \
  -fill '#ffcc00' -draw "rectangle 480,330 720,420" -fill '#8a8a8a' -draw "ellipse 600,430 120,24 0,360" -fill '#e63946' -draw "ellipse 350,220 60,16 0,360" discgolf-korv.jpg
cols=('#ef233c' '#8d99ae' '#edf2f4' '#ffb703' '#219ebc' '#fb8500' '#8ecae6' '#e9c46a' '#2a9d8f' '#e76f51')
args=()
for i in $(seq 0 9); do x=$((150+i*92)); args+=(-fill "${cols[$i]}" -draw "rectangle $x,$((260+(i*37)%90)) $((x+78)),640"); done
convert -size ${W}x${H} xc:'#2b2d42' "${args[@]}" -fill '#5c4033' -draw "rectangle 100,640 1100,680" raamatuklubi-riiul.jpg
for f in *.jpg; do mogrify -quality 78 -strip "$f"; done
enc=(-c:v libx264 -pix_fmt yuv420p -preset slow -movflags +faststart -an)
ffmpeg -loglevel error -y -f lavfi -i "gradients=s=960x540:d=6:c0=0x0030DE:c1=0x00C3FF:c2=0xCEE2FD:speed=0.03:type=radial" -t 6 "${enc[@]}" -crf 30 lainetus.mp4
ffmpeg -loglevel error -y -f lavfi -i "life=s=480x270:mold=10:r=15:ratio=0.1:death_color=#0F172A:life_color=#00C3FF,scale=960:540:flags=neighbor" -t 6 "${enc[@]}" -crf 30 virmalised.mp4
ffmpeg -loglevel error -y -f lavfi -i "mandelbrot=s=960x540:r=25" -t 6 "${enc[@]}" -crf 32 fraktal.mp4
for v in *.mp4; do ffmpeg -loglevel error -y -ss 2 -i "$v" -frames:v 1 -q:v 5 "${v%.mp4}.poster.jpg"; done
ls -la
