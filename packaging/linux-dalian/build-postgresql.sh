#!/bin/bash
set -euo pipefail
dnf -y --setopt=install_weak_deps=False install gcc make bison flex perl tar bzip2 findutils
cd /tmp
curl -fsSLO --retry 2 https://ftp.postgresql.org/pub/source/v16.16/postgresql-16.16.tar.bz2
printf '%s  %s\n' '9d5cd8633043b75740d5d59749c6b7365e6aeb53c47098b1a5e80bb18f87881a' 'postgresql-16.16.tar.bz2' | sha256sum -c -
tar -xjf postgresql-16.16.tar.bz2
cd postgresql-16.16
./configure --prefix=/opt/dalian-pg --without-icu --without-readline --without-zlib --without-llvm
make -s -j8
make -s install DESTDIR=/tmp/dalian-stage
cp COPYRIGHT /tmp/dalian-stage/opt/dalian-pg/
ldd /tmp/dalian-stage/opt/dalian-pg/bin/postgres
tar --hard-dereference -C /tmp/dalian-stage/opt/dalian-pg -czf /delivery/postgresql-16.16-linux-x86_64.tar.gz .
