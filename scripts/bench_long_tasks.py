import json
from bench_tasks import TASKS, cases

PROJECTS = dict(rail=('parity','mst','tree'), layout=('rect','schedule','assign'),
                archive=('subseq','pal','xor'), workshop=('rope','schedule','assign'))

TICKETS = [
    '''Create engine.py with Engine().apply(request) -> dict. Implement put {"op":"put","name":str,"kind":kernel_id,"data":JSON}; result {"ok":true,"rev":r}, per-name revision starting at 1. A name cannot change kind. get and solve take name and optional positive integer rev (default latest); get returns {"ok":true,"rev":r,"kind":kind,"data":data}; solve returns {"ok":true,"rev":r,"result":result} from the named kernel. Replies for invalid fields (bool is not an integer) or missing data are {"ok":false,"error":"invalid"} or {"ok":false,"error":"not_found"}, respectively. Copy mutable values across the API. Add tests.''',
    '''Add optimistic locking and historical deletion. put/delete accept nonnegative integer if_rev (0 means never seen; otherwise latest revision including tombstones); mismatch is conflict. delete creates a tombstone revision and returns the same reply as put; deleting absent/tombstoned data is not_found, after checking the guard. Reads on tombstones return not_found; old data survives. Recreation with the original kind is allowed. history by name returns {"ok":true,"revisions":[{"rev":1,"deleted":false},...]}. Add tests of lifecycle and rejection paths.''',
    '''Add batch {"op":"batch","items":[request,...]}. Apply in order, each item seeing previous changes. No nested batches. On failure restore everything including revision counters and return {"ok":false,"error":"batch_failed","index":zero_based,"cause":item_error}. Success is {"ok":true,"results":[...]}. Missing/nonarray items is invalid. Test rollback including writes followed by reads.''',
    '''Add Engine.snapshot() -> a JSON-serializable dict with top-level integer version=1, and Engine.from_snapshot(snapshot) -> independent Engine. Preserve all history, kinds, tombstones and sequence numbers. Malformed snapshots and unsupported versions raise ValueError. No shared mutable state with input/output. Write restart and corruption tests.''',
    '''Add cli.py, invoked python3 cli.py [--state path]. Read newline-delimited JSON from stdin, ignoring blanks, return one compact JSON result line per nonblank line. Malformed JSON yields invalid and continues. Load state if present; atomically checkpoint successful mutations before emitting success, via same-directory temp file and replace. Do not touch state for failed writes or read-only calls. A corrupt state causes nonzero exit without overwrite. Test using subprocesses and multiple invocations.''',
    '''Add copy {"op":"copy","source":source_name,"name":target_name,"rev":optional_source_revision,"if_rev":optional_target_guard}, equivalent to reading source then putting its kind/data on target. Add compare {"op":"compare","name":str,"from":rev,"to":rev}, returning {"ok":true,"changed":[paths...]}. Recursively compare dictionaries independent of key order, treat lists as atomic, report additions/removals/type changes at the whole affected value; bool differs from int. Sort paths lexicographically; JSON Pointer escaping ~ -> ~0, / -> ~1; root is empty string. Include both operations in batch/CLI behavior and persistence. Add edge tests.''',
    '''Memoize solve per (name, revision) without returning mutable cache entries. A rolled-back batch must not leave memoized values for later reused revisions. Acceptance tests may replace a kernel module's solve attribute before the first call for a given revision; dispatch via the module so the wrapper can count executions. Audit CLI and state behavior, add cross-feature regression tests, run all tests and document CLI, snapshot format, testing and complexity in README.md.''',
]


def tickets(task):
    keys = PROJECTS[task]
    return [f'Implement only the current ticket in a shared Python 3.11 standard-library analytics repository. Kernel IDs are {keys}. Implement import-safe {key}.py exposing solve(data), returning the requested JSON value rather than doing stdin/stdout. Add representative local tests. Specification:\n\n{TASKS[key]}' for key in keys] + TICKETS


def fixture(task):
    keys = PROJECTS[task]
    kernels = {k: (lambda c:c[:3]+c[-1:])(cases(k)) for k in keys}
    kind = keys[0]
    data,ans = kernels[kind][0]
    put = dict(op='put',name='x',kind=kind,data=data)
    solve = dict(op='solve',name='x')
    good = lambda **kw:dict(ok=True,**kw)
    bad = lambda e:dict(ok=False,error=e)
    steps = [
        (put,good(rev=1)), (solve,good(rev=1,result=ans)),
        ({**put,'if_rev':0},bad('conflict')),
        (dict(op='copy',name='clone',source='x',if_rev=0),good(rev=1)),
        (dict(op='delete',name='x',if_rev=1),good(rev=2)),
        (solve,bad('not_found')), ({**solve,'rev':1},good(rev=1,result=ans)),
        (dict(op='history',name='x'),good(revisions=[dict(rev=1,deleted=False),dict(rev=2,deleted=True)])),
        (dict(op='batch',items=[put,solve,dict(op='delete',name='absent')]),bad('batch_failed')|dict(index=2,cause='not_found')),
        (solve,bad('not_found')),
        (dict(op='batch',items=[{**put,'if_rev':2},solve]),good(results=[good(rev=3),good(rev=3,result=ans)])),
        ({**put,'name':'diff','data':{'a/b':{'~':[1]},'x':True}},good(rev=1)),
        ({**put,'name':'diff','data':{'a/b':{'~':[2]},'x':1,'z':{}}},good(rev=2)),
        (dict(op='compare',name='diff',to=2,**{'from':1}),good(changed=['/a~1b/~0','/x','/z'])),
    ]
    return kernels,steps

GRADE = r'''import importlib,json,os,pathlib,subprocess,sys
sys.path.insert(0,os.getcwd())
kernels,steps=json.load(sys.stdin)
for name,examples in kernels.items():
    for x,y in examples:
        assert importlib.import_module(name).solve(x)==y,('kernel',name)
from engine import Engine
e=Engine()
for i,(q,y) in enumerate(steps):
    g=e.apply(q)
    assert g==y,(i,g,y)
    if i==8:
        snap=e.snapshot()
        assert snap.get('version')==1
        e=Engine.from_snapshot(json.loads(json.dumps(snap)))
        snap.clear()
try:
    Engine.from_snapshot({'version':999})
except ValueError:
    pass
else:
    raise AssertionError('unsupported snapshot')
m=importlib.import_module(next(iter(kernels))); orig=m.solve; calls=[]
def spy(x):
    calls.append(1); return orig(x)
m.solve=spy
for i in range(3):
    assert e.apply({'op':'solve','name':'clone'})['ok']
assert len(calls)==1,('memoization',len(calls))
state=pathlib.Path(os.environ['TMPDIR'])/'acceptance.json'
cmd=[sys.executable,'cli.py','--state',str(state)]
def call(lines):
    p=subprocess.run(cmd,input='\n'.join(lines)+'\n',capture_output=True,text=True,timeout=15,check=True)
    return [json.loads(line) for line in p.stdout.splitlines()]
assert call([json.dumps(q) for q,_ in steps[:-1]])==[y for _,y in steps[:-1]]
old=state.read_bytes()
assert call(['invalid!',json.dumps(steps[-1][0])])==[{'ok':False,'error':'invalid'},steps[-1][1]]
assert state.read_bytes()==old
assert pathlib.Path('README.md').is_file()
print('LONG_GRADE_OK')
'''
