#!/usr/bin/env python3
"""A log server for tests/logging.sh: syslog over TLS, as RFC 5425 has it.

    python3 -I logserver.py PORT CERTIFICATE KEY FILE

Writes the text of each message to FILE, a line each, behind its priority,
the program's name and its kind. Ends with 3 when what arrives is no syslog
message behind its length.
"""
import re
import socket
import ssl
import sys

port, cert, key, name = int(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4]
tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain(cert, key)
shape = re.compile(r"<(\d+)>1 \S+T\S+ \S+ (\S+) \d+ (\S+) - (.*)", re.S)
server = socket.create_server(("127.0.0.1", port))
with open(name, "w", buffering=1) as out:
    while True:
        plain, _ = server.accept()
        try:
            conn = tls.wrap_socket(plain, server_side=True)
        except ssl.SSLError as err:
            out.write("refused: %s\n" % err.reason)
            continue
        read = conn.makefile("rb")
        while True:
            size = b""
            while (one := read.read(1)) not in (b"", b" "):
                size += one
            if not size:
                break
            if not size.isdigit():
                sys.exit(3)
            said = shape.fullmatch(read.read(int(size)).decode())
            if not said:
                sys.exit(3)
            out.write("%s %s %s %s\n" % said.groups())
