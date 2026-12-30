"""Example test of step 1 of s6b-meaning-recall (contract clauses S6B1-A to S6B1-G).

The embed call of `pa save` (LLD 4.4, 9.4 with the address rule):

1. With the embed address on `127.0.0.1` and on `localhost`, one save sends one `POST /api/embed` with the
   model `bge-m3`, one input (text + newline + why) and `keep_alive` `30m`. The result has
   `verifier.meaning` `on`, and the stored vector has unit length.
2. With an address that is not loopback, `pa` sends nothing: not to the address and not to a proxy. The
   test names the stub as the HTTP proxy, so a request for the remote name would arrive at the stub.
   The result has `verifier.meaning` `off`, one `embed_fail` line with the reason
   `embed_remote_refused` is logged, and the entry is stored.

3. `pa` uses no proxy, also for a loopback name in capital letters. The test names a second stub as the
   proxy: the embed stub gets the request and the second stub gets nothing.

The binary before this work sends no `keep_alive`, it sends the text of case 2 to the proxy, and it sends
the request for `http://LOCALHOST:<port>` of case 3 to the proxy.
"""
import unittest

from s6b_helper import KEEP, MODEL, REMOTE, S6BCase, length, unblob

TEXT = "Check the login page before the friday release"
WHY = "the owner asked for it"


class S6B1Example(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()

    def test_s6b1_a_save_sends_one_request_with_keep_alive(self):
        stub = self.stub()
        for n, host in enumerate(("127.0.0.1", "localhost")):
            text = "%s, part %d" % (TEXT, n)
            res = self.task(self.root, text, WHY, PA_EMBED_URL="http://%s:%d" % (host, stub.port))
            self.assertEqual(res["verifier"]["meaning"], "on", host)
            self.assertEqual(len(stub.requests), n + 1, host)
            req = stub.requests[n]
            self.assertEqual((req["method"], req["target"]), ("POST", "/api/embed"))
            self.assertEqual(req["body"], {"model": MODEL, "input": [text + "\n" + WHY], "keep_alive": KEEP})
            rows = self.rows(self.project_db(self.root), "SELECT model, vec FROM entry_vecs WHERE entry_id = ?",
                             (res["id"],))
            self.assertEqual([(r["model"], len(r["vec"])) for r in rows], [(MODEL, 4096)])
            self.assertAlmostEqual(length(unblob(rows[0]["vec"])), 1.0, delta=0.001)
        self.assertEqual(self.events("embed_fail"), [])

    def test_s6b1_an_address_that_is_not_loopback_gets_no_request(self):
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY, PA_EMBED_URL=REMOTE, **self.proxy_env(stub))
        self.assertEqual(stub.requests, [])                       # nothing left the process
        self.assertEqual(res["verifier"]["meaning"], "off")
        self.assertEqual(res["status"], "proposed")               # the save itself works
        fails = self.events("embed_fail")
        self.assertEqual([e.get("reason") for e in fails], ["embed_remote_refused"])
        self.assertEqual(self.rows(self.project_db(self.root), "SELECT entry_id FROM entry_vecs"), [])


    def test_s6b1_g_no_proxy_for_a_loopback_address(self):
        proxy = self.second_stub()
        stub = self.stub()
        for n, host in enumerate(("LOCALHOST", "Localhost", "localhost", "127.0.0.1")):
            res = self.task(self.root, "%s, case %d" % (TEXT, n), WHY,
                            PA_EMBED_URL="http://%s:%d" % (host, stub.port), **self.proxy_env(proxy))
            self.assertEqual(proxy.requests, [], host)                # nothing goes to the proxy
            self.assertEqual(res["verifier"]["meaning"], "on", host)
            self.assertEqual([r["target"] for r in stub.requests], ["/api/embed"] * (n + 1), host)
        self.assertEqual(self.events("embed_fail"), [])

if __name__ == "__main__":
    unittest.main()
