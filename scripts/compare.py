"""Compare warm-cache process startup, one session listing, and shutdown."""
import json, os, statistics, subprocess, sys, tempfile, time

programs = [(sys.argv[1], 'GIORS_HOME', 'session.list'), ('bin/gior', 'GIOR_HOME', 'listSessions')]
with tempfile.TemporaryDirectory() as root:
    samples = {path: [] for path, _, _ in programs}
    for trial in range(32):
        for path, key, method in programs[::(-1 if trial%2 else 1)]:
            env = {**os.environ, key: os.path.join(root, key)}
            request = json.dumps(dict(jsonrpc='2.0', method=method, id=1, params={}))+'\n'
            t=time.perf_counter_ns()
            with subprocess.Popen([path,'rpc'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True,env=env) as proc:
                proc.stdin.write(request)
                proc.stdin.flush()
                import select
                if not select.select([proc.stdout],[],[],5)[0]:
                    proc.kill()
                    raise TimeoutError(path)
                reply=json.loads(proc.stdout.readline())
                assert reply.get('id')==1 and 'result' in reply,reply
                proc.communicate(timeout=5)
                assert proc.returncode==0
            ms=(time.perf_counter_ns()-t)/1e6
            if trial>=2: samples[path].append(ms)
    for path,times in samples.items():
        print(path, f'{statistics.median(times):.2f} ms median, {os.path.getsize(path)/2**20:.2f} MiB')
