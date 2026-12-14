"""Offline RPC/ACP integration with the installed binary and a mock chat API."""
import json
import os
import pathlib
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Mock(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, payload):
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(json.dumps(payload).encode())

    def do_GET(self):
        self.respond({'data': [{'id': 'model'}]})

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        msg = req['messages'][-1]
        if msg['content'] == 'execute':
            code = "assert(not sh and not io);print(custom(6),read('sample.txt'))"
            result = {'tool_calls': [{'id': 'abc', 'type': 'function', 'function': {
                'name': 'lua', 'arguments': json.dumps({'code': code})}}]}
        else:
            result = {'content': 'ok' if msg['role'] == 'user' else msg['content']}
        self.respond({'choices': [{'message': result}]})


def start(mode):
    return subprocess.Popen([binary, mode, '--exclude', 'sh'], cwd=cwd, env=env,
                            text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE)


def read(proc):
    line = proc.stdout.readline()
    assert line, 'unexpected EOF'
    msg = json.loads(line)
    assert 'error' not in msg, msg
    return msg


def call(proc, method, **params):
    msg = dict(id=1, jsonrpc='2.0', method=method, params=params)
    proc.stdin.write(json.dumps(msg)+'\n')
    proc.stdin.flush()
    while True:
        reply = read(proc)
        if 'id' in reply:
            return reply['result']
        events.append(reply['params'])


def stop(proc):
    proc.stdin.close()
    assert proc.wait(timeout=5) == 0


binary = os.path.abspath(os.environ.get('GIOR_BINARY', 'bin/gior'))
with tempfile.TemporaryDirectory() as tmp, ThreadingHTTPServer(('127.0.0.1', 0), Mock) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    cwd = pathlib.Path(tmp).resolve()
    env = dict(os.environ, GIOR_HOME=str(cwd/'home'))
    plug = cwd/'.gior/plugins/example'
    plug.mkdir(parents=True)
    (plug/'init.lua').write_text("require('gior').fn('custom',require('util'))")
    (plug/'util.lua').write_text('return function(v) return v*7 end')
    (cwd/'sample.txt').write_text('test')
    events = []
    rpc = start('rpc')
    assert call(rpc, 'listPlugins') == ['example']
    call(rpc, 'saveProvider', Name='mock', URL='http://127.0.0.1:%d' % server.server_port, Protocol='chat')
    call(rpc, 'reload')
    ident = call(rpc, 'turn', Provider='mock', Model='model', Text='execute')['ID']
    while not any(ev['Kind'] == 'turn.finished' for ev in events):
        events.append(read(rpc)['params'])
    assert any(ev['Kind'] == 'tool.finished' and ev['Text'] == '42\ttest\n' for ev in events), events
    assert call(rpc, 'getSession', ID=ident)['Info']['ID'] == ident
    stop(rpc)
    acp = start('acp')
    assert call(acp, 'initialize', protocolVersion=1)['protocolVersion'] == 1
    sid = call(acp, 'session/new', cwd=str(cwd), mcpServers=[])['sessionId']
    events.clear()
    result = call(acp, 'session/prompt', sessionId=sid, prompt=[{'type':'text', 'text':'hi'}])
    assert result['stopReason'] == 'end_turn' and events[0]['update']['content']['text'] == 'ok'
    stop(acp)
    acp = start('acp')
    call(acp, 'initialize', protocolVersion=1)
    call(acp, 'session/load', sessionId=sid, cwd=str(cwd), mcpServers=[])
    stop(acp)
    server.shutdown()
    print('RPC and ACP smoke passed')
