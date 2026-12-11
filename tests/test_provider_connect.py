import os
import unittest
from unittest.mock import AsyncMock, Mock, patch

import httpx2

from giorlib import Giorlib, Provider
from giorlib.llm import factory
from giortui.commands import cmd_connect


AMBIENT = {
    "OPENAI_API_KEY": "ambient-key", "OPENAI_BASE_URL": "https://ambient.example/v1",
    "OPENAI_ORG_ID": "ambient-org", "OPENAI_PROJECT_ID": "ambient-project",
    "OPENAI_ADMIN_KEY": "ambient-admin", "OPENAI_CUSTOM_HEADERS": "Authorization: ambient\nX-Ambient: yes",
}


class ProviderConnectTests(unittest.IsolatedAsyncioTestCase):
    async def test_openai_preset_and_cancel_do_not_change_fresh_session(self):
        with patch.dict(os.environ, AMBIENT):
            async with Giorlib(db_path=":memory:") as g:
                active = await g.start(await g.session.new())
                self.assertIn("/connect", active.check_ready())
                app = Mock(g=g, session=active, pick=AsyncMock(return_value="openai"),
                           ask=AsyncMock(side_effect=["openai", "", None]))
                await cmd_connect(app, ["add"])
                self.assertEqual(app.ask.await_args.kwargs["default"], "")
                self.assertEqual(g.provider.list(), [])
                self.assertIsNone(active.info.provider)

    async def test_provider_and_model_listing_ignore_sdk_environment(self):
        requests = []

        def respond(request):
            requests.append(request)
            return httpx2.Response(200, json={"object": "list", "data": []})

        client_cls = factory.DefaultAsyncHttpxClient
        with patch.dict(os.environ, AMBIENT), patch.object(factory, "DefaultAsyncHttpxClient",
                side_effect=lambda **kw: client_cls(transport=httpx2.MockTransport(respond), **kw)):
            provider = Provider("custom", "http://local.example/v1", "literal",
                                headers={"X-Explicit": "value", "OpenAI-Project": "configured"})
            async with factory.make_client(provider) as client:
                await client.models.list()
            await factory.list_models(Provider("default", key="$OPENAI_API_KEY"))
            await factory.list_models(Provider("local", "http://local.example/v1"))
        self.assertEqual([str(request.url) for request in requests], [
            "http://local.example/v1/models", "https://api.openai.com/v1/models", "http://local.example/v1/models"])
        self.assertEqual(requests[0].headers["Authorization"], "Bearer literal")
        self.assertEqual(requests[0].headers["OpenAI-Project"], "configured")
        self.assertEqual(requests[0].headers["X-Explicit"], "value")
        self.assertEqual(requests[1].headers["Authorization"], "Bearer ambient-key")
        self.assertNotIn("Authorization", requests[2].headers)
        for request in requests:
            self.assertNotIn("X-Ambient", request.headers)
            self.assertNotIn("OpenAI-Organization", request.headers)
        self.assertNotIn("OpenAI-Project", requests[1].headers)

    async def test_missing_reference_reports_name(self):
        with patch.dict(os.environ, {**AMBIENT, "GIOR_MISSING_KEY": ""}):
            p = Provider("custom", key="$GIOR_MISSING_KEY")
            with self.assertRaisesRegex(ValueError, r"\$GIOR_MISSING_KEY"):
                await factory.list_models(p)
