"""Serves the feeds in ./feeds on 127.0.0.1, and controls them through three extra paths.

/use/<feed>               selects the feed that every later request reads
/stall/<suffix>/<percent> stops halfway through each file with that suffix
/stalled                  succeeds when a file has stopped
"""

import http.server
import os
import sys


class Handler(http.server.SimpleHTTPRequestHandler):
    feed = "missing"
    stall = None
    stalled = False

    def answer(self, status):
        self.send_response(status)
        self.end_headers()

    def do_GET(self):
        command, *arguments = self.path.strip("/").split("/")
        if command == "use":
            Handler.feed = arguments[0]
            Handler.stall = None
            self.answer(204)
        elif command == "stall":
            Handler.stall = (arguments[0], int(arguments[1]))
            Handler.stalled = False
            self.answer(204)
        elif command == "stalled":
            self.answer(204 if Handler.stalled else 404)
        else:
            self.path = f"/{Handler.feed}{self.path}"
            print("sent", self.path, file=sys.stderr, flush=True)
            super().do_GET()

    def copyfile(self, source, outputfile):
        if Handler.stall and self.path.endswith(Handler.stall[0]):
            size = os.fstat(source.fileno()).st_size * Handler.stall[1] // 100
            while size > 0:
                size -= outputfile.write(source.read(min(size, 1 << 20)))
            Handler.stalled = True
            # The client disappears when its power is cut.
            self.connection.recv(1)
        else:
            super().copyfile(source, outputfile)


os.chdir("feeds")
http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
