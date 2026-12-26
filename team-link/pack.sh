#!/bin/sh
# Builds the two downloads. The Mac program holds both kinds of processor.
set -e
cd "$(dirname "$0")"; O=${1:?say which new folder to write to}; mkdir -p $O/win/Team-Link $O/mac/Team-Link
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o $O/win/Team-Link/Team-Link.exe .
for a in amd64 arm64; do CGO_ENABLED=0 GOOS=darwin GOARCH=$a go build -trimpath -ldflags="-s -w" -o $O/$a .; done
python3 - "$O/" <<'P'
import struct,sys
O=sys.argv[1];a=[(0x01000007,3,open(O+'amd64','rb').read()),(0x0100000c,0,open(O+'arm64','rb').read())]
out=struct.pack('>II',0xcafebabe,2);off=1<<14;body=b'';hdr=b''
for c,s,d in a:
    hdr+=struct.pack('>IIIII',c,s,off,len(d),14);body+=b'\0'*(off-(1<<14)-len(body))+d;off=(off+len(d)+0x3fff)&~0x3fff
h=out+hdr;open(O+'mac/Team-Link/Team Link','wb').write(h+b'\0'*((1<<14)-len(h))+body)
P
chmod 755 "$O/mac/Team-Link/Team Link"
for p in win mac; do cp README.md LICENSE $O/$p/Team-Link/; cp static/geist-licence.txt $O/$p/Team-Link/; done
(cd $O/win && zip -qr ../Team-Link-demo-windows.zip Team-Link); (cd $O/mac && zip -qr ../Team-Link-demo-mac.zip Team-Link)
