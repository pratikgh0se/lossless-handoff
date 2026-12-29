"""Step 1: the embed call of `pa save`."""
from s6b_helper import KEEP, MODEL, REMOTE, S6BCase, dot, length, reasons, text_vec, unblob

TEXT = "Check the login page before the friday release"
WHY = "the owner asked for it"


class Base(S6BCase):
    def setUp(self):
        super().setUp()
        self.root = self.session()

    def vecs(self):
        return self.rows(self.project_db(self.root), "SELECT entry_id, model, vec FROM entry_vecs")

    def stored(self, entry_id):
        return len(self.rows(self.project_db(self.root), "SELECT id FROM entries WHERE id = ?", (entry_id,)))


class KeepAlive(Base):
    def test_S6B1_A_save_sends_one_exact_request(self):
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY)
        self.assertEqual(res["verifier"]["meaning"], "on")
        self.assertEqual([(r["method"], r["target"], r["body"]) for r in stub.requests],
                         [("POST", "/api/embed", {"model": MODEL, "input": [TEXT + "\n" + WHY], "keep_alive": KEEP})])
        self.assertEqual(self.events("embed_fail"), [])

    def test_S6B1_A_stored_vector_is_the_unit_stub_vector(self):
        self.stub()
        res = self.task(self.root, TEXT, WHY)
        rows = self.vecs()
        self.assertEqual([(r["entry_id"], r["model"], len(r["vec"])) for r in rows], [(res["id"], MODEL, 4096)])
        vec = unblob(rows[0]["vec"])
        self.assertAlmostEqual(length(vec), 1.0, delta=0.001)
        self.assertAlmostEqual(dot(vec, text_vec(TEXT + "\n" + WHY)) / 3.0, 1.0, delta=0.001)

    def test_S6B1_A_empty_why_input(self):
        stub = self.stub()
        self.task(self.root, TEXT, "")
        self.assertEqual(stub.inputs(), [TEXT + "\n"])

    def test_S6B1_B_slash_at_the_end_of_the_url(self):
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY, PA_EMBED_URL=stub.url + "/")
        self.assertEqual(res["verifier"]["meaning"], "on")
        self.assertEqual([r["target"] for r in stub.requests], ["/api/embed"])


class NotLoopback(Base):
    def refused(self, form):
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY, PA_EMBED_URL=form.replace("<port>", str(stub.port)),
                        **self.proxy_env(stub))
        self.assertEqual(stub.requests, [])
        self.assertEqual(res["verifier"]["meaning"], "off")
        self.assertEqual(reasons(self), ["embed_remote_refused"])

    def test_S6B1_C_remote_name(self):
        self.refused(REMOTE)

    def test_S6B1_C_name_that_starts_with_localhost(self):
        self.refused("http://localhost.example.test:<port>")

    def test_S6B1_C_name_that_starts_with_127_0_0_1(self):
        self.refused("http://127.0.0.1.example.test:<port>")

    def test_S6B1_C_other_ip_literal(self):
        self.refused("http://192.0.2.7:<port>")

    def test_S6B1_C_all_zero_address(self):
        self.refused("http://0.0.0.0:<port>")

    def test_S6B1_C_number_that_is_not_dotted(self):
        self.refused("http://2130706433:<port>")

    def test_S6B1_C_user_part_before_a_remote_name(self):
        self.refused("http://user@embed.example.test:<port>")

    def test_S6B1_C_loopback_text_in_the_user_part(self):
        self.refused("http://127.0.0.1:<port>@embed.example.test/")

    def test_S6B1_C_empty_host(self):
        self.refused("http://:<port>")

    def test_S6B1_C_url_that_cannot_be_parsed(self):
        self.refused("http://[::1:<port>")

    def test_S6B1_D_entry_is_stored_with_no_vector(self):
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY, PA_EMBED_URL=REMOTE, **self.proxy_env(stub))
        self.assertEqual((res["status"], self.stored(res["id"]), self.vecs()), ("proposed", 1, []))

    def test_S6B1_D_refused_save_ends_within_1_second(self):
        stub = self.stub()
        times = []
        for text in ("Rotate the staging certificate each quarter", "Archive the billing exports after ninety days",
                     "Review the onboarding checklist with support"):
            seconds, (code, _, _) = self.timed("save", "--kind", "task", "--text", text, "--why", WHY, cwd=self.root,
                                               CLAUDE_CODE_SESSION_ID="sess-s6b-0001", PA_EMBED_URL=REMOTE,
                                               **self.proxy_env(stub))
            self.assertEqual(code, 0)
            times.append(seconds)
        self.assertLessEqual(min(times), 1.0)


class FailedCall(Base):
    def failed(self, reason, stub=None, **env):
        res = self.task(self.root, TEXT, WHY, **env)
        self.assertEqual(res["verifier"]["meaning"], "off")
        self.assertEqual((self.stored(res["id"]), self.vecs()), (1, []))
        self.assertEqual(reasons(self), [reason])
        if stub:
            self.assertLessEqual(len(stub.requests), 1)

    def bad(self, data):
        stub = self.stub()
        stub.answer = lambda body: (200, data)
        self.failed("embed_bad_answer", stub)

    def test_S6B1_E_service_off(self):
        self.failed("embed_unreachable")

    def test_S6B1_E_status_500(self):
        self.failed("embed_bad_answer", self.stub(status=500))

    def test_S6B1_E_timeout(self):
        self.failed("embed_timeout", self.stub(delay=1.5), PA_EMBED_TIMEOUT_S="1")

    def test_S6B1_E_vector_of_1023_numbers(self):
        self.bad(('{"embeddings":[[%s]]}' % ",".join(["1"] * 1023)).encode())

    def test_S6B1_E_two_vectors_for_one_input(self):
        one = "[%s]" % ",".join(["1"] * 1024)
        self.bad(('{"embeddings":[%s,%s]}' % (one, one)).encode())

    def test_S6B1_E_vector_of_zeros(self):
        self.bad(('{"embeddings":[[%s]]}' % ",".join(["0"] * 1024)).encode())

    def test_S6B1_E_answer_is_not_json(self):
        self.bad(b"this is not json")


class LogLine(Base):
    def test_R2_save_line_has_no_job_id(self):
        self.task(self.root, TEXT, WHY)
        self.assertEqual(["job_id" in e for e in self.events("embed_fail")], [False])


class NoChange(Base):
    def test_S6B1_F_meaning_search_false(self):
        self.config(meaning_search=False)
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY)
        self.assertEqual(res["verifier"]["meaning"], "off")
        self.assertEqual((stub.requests, self.events("embed_fail")), ([], []))

    def test_S6B1_F_secret_refusal_sends_nothing(self):
        from s6b_helper import made_up_key
        stub = self.stub()
        code, res = self.pa_json("save", "--kind", "task", "--text", "the key is " + made_up_key(), "--why", WHY,
                                 cwd=self.root, CLAUDE_CODE_SESSION_ID="sess-s6b-0001")
        self.assertEqual((code, res.get("reason")), (1, "secret:github"))
        self.assertEqual(stub.requests, [])

    def test_S6B1_F_redirect_is_not_followed(self):
        other = self.second_stub()
        stub = self.stub(status=302)
        stub.extra_headers = {"Location": other.url + "/api/embed"}
        self.task(self.root, TEXT, WHY)
        self.assertEqual((len(stub.requests), len(other.requests)), (1, 0))
        self.assertEqual(reasons(self), ["embed_bad_answer"])


class NoProxy(Base):
    def direct(self, host):
        proxy = self.second_stub()
        stub = self.stub()
        res = self.task(self.root, TEXT, WHY, PA_EMBED_URL="http://%s:%d" % (host, stub.port),
                        **self.proxy_env(proxy))
        self.assertEqual(proxy.requests, [])
        self.assertEqual([r["target"] for r in stub.requests], ["/api/embed"])
        self.assertEqual(res["verifier"]["meaning"], "on")
        self.assertEqual(self.events("embed_fail"), [])

    def test_S6B1_G_no_proxy_uppercase_localhost(self):
        self.direct("LOCALHOST")

    def test_S6B1_G_no_proxy_capitalised_localhost(self):
        self.direct("Localhost")

    def test_S6B1_G_no_proxy_localhost(self):
        self.direct("localhost")

    def test_S6B1_G_no_proxy_127_0_0_1(self):
        self.direct("127.0.0.1")
