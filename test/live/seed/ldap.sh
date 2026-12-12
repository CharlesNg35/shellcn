#!/bin/sh
# Writes the bootstrap LDIF (OUs, groups, 1200 users) before slapd first starts.
set -eu
out=/container/service/slapd/assets/config/bootstrap/ldif/custom/50-live-seed.ldif
mkdir -p "$(dirname "$out")"
{
  for ou in people groups services; do
    printf 'dn: ou=%s,dc=live,dc=test\nobjectClass: organizationalUnit\nou: %s\n\n' "$ou" "$ou"
  done
  i=1
  while [ "$i" -le 1200 ]; do
    printf 'dn: uid=user%d,ou=people,dc=live,dc=test\nobjectClass: inetOrgPerson\nuid: user%d\ncn: User %d\nsn: Seed\nmail: user%d@live.test\ntelephoneNumber: +1 555 %04d\n\n' "$i" "$i" "$i" "$i" "$i"
    i=$((i + 1))
  done
  printf 'dn: cn=admins,ou=groups,dc=live,dc=test\nobjectClass: groupOfNames\ncn: admins\nmember: uid=user1,ou=people,dc=live,dc=test\nmember: uid=user2,ou=people,dc=live,dc=test\n\n'
  printf 'dn: cn=unicode,ou=services,dc=live,dc=test\nobjectClass: inetOrgPerson\ncn: unicode\nsn: Seed\ndescription:: %s\n\n' "$(printf 'Zoë Ünïcødé 你好' | base64)"
} > "$out"
exec /container/tool/run --copy-service "$@"
