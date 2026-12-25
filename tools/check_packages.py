#!/usr/bin/env python3
"""Verify the release packages in dist/: format, control fields, maintainer
scripts, the static executable for each CPU and the current plugin files.

    python3 tools/check_packages.py [dist]
"""
import hashlib
import io
from pathlib import Path
import struct
import sys
import tarfile

ROOT = Path(__file__).resolve().parents[1]
VERSION = next(line.split('=', 1)[1].strip() for line in (ROOT / 'Makefile').read_text().splitlines()
               if line.startswith('VERSION ?='))
NAME = 'enigma2-plugin-extensions-buketmatik'
EM_MIPS, EM_ARM, EM_AARCH64 = 8, 40, 183
ELF32, ELF64 = 1, 2
PT_INTERP, PT_DYNAMIC = 3, 2

# file, format, ELF machine, ELF class, Debian architecture
PACKAGES = [
    ('buketmatik_mipsel.ipk', 'ipk', EM_MIPS, ELF32, None),
    ('buketmatik_armv7.ipk', 'ipk', EM_ARM, ELF32, None),
    ('buketmatik_aarch64.ipk', 'ipk', EM_AARCH64, ELF64, None),
    ('buketmatik_mipsel.deb', 'deb', EM_MIPS, ELF32, 'mipsel'),
    ('buketmatik_armhf.deb', 'deb', EM_ARM, ELF32, 'armhf'),
    ('buketmatik_arm64.deb', 'deb', EM_AARCH64, ELF64, 'arm64'),
]


def members(path):
    data = path.read_bytes()
    assert data[:8] == b'!<arch>\n', 'not an ar archive'
    offset, result = 8, []
    while offset < len(data):
        header = data[offset:offset + 60]
        assert len(header) == 60 and header[58:60] == b'`\n'
        name = header[:16].decode().strip().rstrip('/')
        size = int(header[48:58])
        offset += 60
        result.append((name, data[offset:offset + size]))
        offset += size + size % 2
    assert offset == len(data)
    return result


def files(data):
    """name -> (mode, bytes or None for folders), in archive order."""
    out = {}
    with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as archive:
        for m in archive:
            name = m.name[2:] if m.name.startswith('./') else m.name
            assert m.uid == 0 and m.gid == 0, name + ' not owned by root'
            out[name] = (m.mode, archive.extractfile(m).read() if m.isfile() else None)
    return out


def check_binary(binary, machine, elf_class):
    assert binary[:4] == b'\x7fELF', 'not ELF'
    assert binary[4] == elf_class, 'wrong ELF class'
    assert binary[5] == 1, 'expected little-endian ELF'
    e_type, e_machine = struct.unpack_from('<HH', binary, 16)
    assert e_machine == machine, 'wrong CPU: %d' % e_machine
    assert e_type == 2, 'not a static executable (ET_EXEC)'
    if elf_class == ELF32:
        phoff, = struct.unpack_from('<I', binary, 28)
        phentsize, phnum = struct.unpack_from('<HH', binary, 42)
    else:
        phoff, = struct.unpack_from('<Q', binary, 32)
        phentsize, phnum = struct.unpack_from('<HH', binary, 54)
    for i in range(phnum):
        p_type, = struct.unpack_from('<I', binary, phoff + i * phentsize)
        assert p_type not in (PT_INTERP, PT_DYNAMIC), 'needs shared libraries'


def check(dist, filename, fmt, machine, elf_class, deb_arch):
    path = dist / filename
    ar = members(path)
    assert [n for n, _ in ar] == ['debian-binary', 'control.tar.gz', 'data.tar.gz'], [n for n, _ in ar]
    ar = dict(ar)
    assert ar['debian-binary'] == b'2.0\n'

    control = files(ar['control.tar.gz'])
    fields = dict(line.split(': ', 1) for line in control['control'][1].decode().splitlines() if not line.startswith(' '))
    assert fields['Package'] == NAME, fields
    assert fields['Version'] == VERSION, fields
    assert fields['Architecture'] == (deb_arch or 'all'), fields
    for field in ('Replaces', 'Conflicts'):
        assert 'dreaminator' in fields[field].split(', '), fields
    assert 'Depends' not in fields, fields
    # With some opkg versions a recommended package that cannot be downloaded fails the installation.
    assert 'Recommends' not in fields, fields
    if fmt == 'ipk':
        assert 'Installed-Size' not in fields, fields
    else:
        assert int(fields['Installed-Size']) > 0, fields
    for script in ('preinst', 'postinst', 'prerm', 'postrm'):
        mode, text = control[script]
        assert mode == 0o755, script + ' not executable'
        assert b'\r' not in text, script + ' has CRLF'
        assert text.startswith(b'#!/bin/sh\n') and b'[ -n "$D" ]' in text, script + ' lacks the offline-build guard'

    data = files(ar['data.tar.gz'])
    mode, binary = data['usr/bin/buketmatik']
    assert mode == 0o755
    check_binary(binary, machine, elf_class)
    assert data['etc/init.d/buketmatik'] == (0o755, (ROOT / 'packaging/buketmatik.init').read_bytes())
    unit = data.get('lib/systemd/system/buketmatik.service')
    if fmt == 'deb':
        assert unit == (0o644, (ROOT / 'packaging/buketmatik.service').read_bytes()), 'systemd unit'
        sums = control['md5sums'][1].decode().splitlines()
        regular = {n: b for n, (_, b) in data.items() if b is not None}
        assert sorted(sums) == sorted('%s  %s' % (hashlib.md5(b).hexdigest(), n) for n, b in regular.items()), 'md5sums'
    else:
        assert unit is None, 'systemd unit in an opkg package'
    assert data['etc/buketmatik/config.xml.example'][1] == (ROOT / 'packaging/config.xml.example').read_bytes()
    for name in ['LICENSE', 'THIRD_PARTY_NOTICES.md']:
        assert data['usr/share/doc/buketmatik/' + name][1] == (ROOT / name).read_bytes()
    # Compare every shipped plugin file, including branding, fonts and EPG entry.
    for source in sorted((ROOT / 'plugin').rglob('*')):
        if not source.is_file() or '__pycache__' in source.parts or source.suffix in ('.pyc', '.pyo') or source.name.startswith('.'):
            continue
        dest = 'usr/lib/enigma2/python/Plugins/Extensions/' + source.relative_to(ROOT / 'plugin').as_posix()
        want = source.read_bytes()
        if source.name == 'version.py':
            stamped = want.replace(b'\nVERSION = "dev"\n', b'\nVERSION = "%s"\n' % VERSION.encode())
            assert stamped != want, 'version.py has no line to stamp'
            want = stamped
        assert data[dest][1] == want, 'stale/missing plugin asset: ' + dest
    assert not any(n.endswith(('.pyc', '.pyo')) or '__pycache__' in n for n in data), 'compiled leftovers'
    print('%s: %s, version %s, CPU, scripts and all plugin assets OK' % (filename, fields['Architecture'], VERSION))
    return binary


if __name__ == '__main__':
    dist = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / 'dist'
    binaries = {}
    for package in PACKAGES:
        binary = check(dist, *package)
        # The .ipk and the .deb of a CPU carry the same executable.
        assert binaries.setdefault(package[2], binary) == binary, package[0] + ': executable differs from the other format'
