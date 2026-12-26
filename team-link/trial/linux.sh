#!/bin/bash
# The two-computer trial on one Linux machine. The lead, the colleague and a
# file server each have a network of their own, and a router with a firewall
# joins them. Needs root, samba, cifs-utils and tcpdump. Give it the folder
# that holds `kit`, `team-link` and `trial`.
set -euo pipefail
bin=$1; work=$(mktemp -d); chmod 755 "$work"
in_() { local n=$1; shift; nsenter --net=/run/netns/"$n" "$@"; } # the network only, so that mounts stay

ip netns add router
in_ router sysctl -qw net.ipv4.ip_forward=1
i=0
for n in lead colleague files; do
  i=$((i + 1))
  ip netns add $n
  ip link add $n-r netns router type veth peer name eth0 netns $n
  in_ router ip addr add 10.77.$i.1/24 dev $n-r; in_ router ip link set $n-r up
  in_ $n ip addr add 10.77.$i.2/24 dev eth0; in_ $n ip link set eth0 up; in_ $n ip link set lo up
  in_ $n ip route add default via 10.77.$i.1
done

# A file server that asks for a password, as an office one does.
mkdir -p "$work/share" "$work/smb"; useradd -M -s /usr/sbin/nologin research 2>/dev/null || true
chown research "$work/share"
cat > "$work/smb.conf" <<CONF
[global]
  server role = standalone server
  server min protocol = SMB3
  private dir = $work/smb
  lock directory = $work/smb
  state directory = $work/smb
  cache directory = $work/smb
  pid directory = $work/smb
  ncalrpc dir = $work/smb/rpc
  log file = $work/smb/log
  disable netbios = yes
[research]
  path = $work/share
  read only = no
  valid users = research
CONF
printf 'trial-pass\ntrial-pass\n' | smbpasswd -c "$work/smb.conf" -s -a research
in_ files smbd -D -s "$work/smb.conf"

firewall() { # says which traffic the router lets through
  in_ router iptables -F FORWARD; in_ router iptables -P FORWARD DROP
  in_ router iptables -A FORWARD -m state --state ESTABLISHED,RELATED -j ACCEPT
  in_ router iptables -A FORWARD -d 10.77.3.2 -p tcp --dport 445 -j ACCEPT
  if [ "$1" = open ]; then in_ router iptables -A FORWARD -s 10.77.2.2 -d 10.77.1.2 -p tcp --dport 8322 -j ACCEPT; fi
}
slow() { for n in lead colleague files; do in_ router tc qdisc replace dev $n-r root netem "$@"; done; }

failed=0
run() { # name, route, then settings
  local name=$1 route=$2; shift 2
  echo; echo "=== $name"
  local h="$work/handoff-$RANDOM"; mkdir -m 777 "$h"
  local share_l= share_c=
  if [ "$route" = drive ]; then share_l=/mnt/lead share_c=/mnt/colleague; fi
  local all=(KIT="$bin/kit" TEAMLINK="$bin/team-link" HANDOFF="$h" ROUTE="$route" OFFICE_PORT=8322 "$@")
  in_ router tcpdump -Z root -i any -w "$h/packets" -U 2> "$h/dump.log" & local dump=$!
  sleep 1
  in_ lead unshare -u sh -c 'hostname lead-pc; exec "$@"' - env "${all[@]}" TRIAL=lead SHARE=$share_l "$bin/trial" -test.v -test.run TestTrial > "$h/lead.log" 2>&1 & local a=$!
  in_ colleague unshare -u sh -c 'hostname colleague-pc; exec "$@"' - env "${all[@]}" TRIAL=colleague SHARE=$share_c "$bin/trial" -test.v -test.run TestTrial > "$h/colleague.log" 2>&1 & local b=$!
  if [[ " $* " == *" OUTAGE=1 "* ]]; then
    until [ -e "$h/cut the drive" ] || ! kill -0 $a 2>/dev/null; do sleep 0.2; done
    in_ router iptables -I FORWARD -d 10.77.3.2 -j DROP; sleep 5; in_ router iptables -D FORWARD -d 10.77.3.2 -j DROP
    touch "$h/drive is back"
  fi
  wait $a || failed=1; wait $b || failed=1
  sleep 1; kill $dump; wait $dump 2>/dev/null || true
  cat "$h/lead.log" "$h/colleague.log"
  local seen; seen=$(tcpdump -r "$h/packets" 2>/dev/null | wc -l); echo "packets seen by the router: $seen"
  if [ "$seen" = 0 ]; then cat "$h/dump.log"; failed=1; fi
  if grep -aqE 'Zebedee|z[0-9]+@example|TL1-' "$h/packets"; then echo "FAIL: names can be read on the network"; failed=1; else echo "no names can be read on the network"; fi
}

firewall shut
run "Office network, firewall shut" office BLOCKED=1
firewall open
run "Office network, firewall open" office
slow delay 40ms 10ms loss 1%
run "Office network, slow and losing packets, as at home on a VPN" office
slow delay 0ms

for n in lead colleague; do
  mkdir -p /mnt/$n
  in_ $n mount -t cifs //10.77.3.2/research /mnt/$n -o username=research,password=trial-pass,vers=3.1.1,nosharesock
done
firewall shut
run "Network drive, with the lead and colleague unable to reach each other, and the drive going away" drive OUTAGE=1
slow delay 15ms
run "Network drive, on a slower connection" drive
ls -laR "$work/share"
if grep -raqE 'Zebedee|example\.org|HTTP/1' "$work/share"; then echo "FAIL: names can be read on the drive"; failed=1; fi
umount /mnt/lead /mnt/colleague
exit $failed
