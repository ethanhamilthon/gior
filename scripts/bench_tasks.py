"""Prompts and deterministic black-box test cases for the TUI benchmark."""
from collections import defaultdict
from itertools import permutations
import random

MOD = 998244353
COMMON = "Implement solution.py in the current directory using only Python 3.11 standard library. Read one JSON object from stdin, write exactly one JSON result to stdout. Do not install dependencies. Test your solution locally if useful; evaluation uses hidden tests."
TASKS = {
    "parity": """Dynamic parity constraints. Input {"n":n,"ops":[...]}; vertices 0..n-1. ["+",id,u,v,p] adds constraint color[u] XOR color[v] = p (p=0 or 1); ["-",id] removes a currently active constraint. IDs are integers, unique while active, reusable after removal. Parallel edges and self-loops are allowed. ["?",u,v] appends "unknown" if disconnected, "conflict" if their shared component has no consistent coloring, otherwise the integer implied XOR. Conflicts in other components are irrelevant. ["#"] appends the number of consistent assignments to all n vertices modulo 998244353 (zero if any component conflicts). Return the list of answers. n, len(ops) <= 160000. Aim for near-linear up to polylog factors; offline processing allowed. Example input {"n":3,"ops":[["#"],["+",7,0,1,1],["?",1,0],["?",1,2],["#"],["+",9,1,1,1],["?",0,1],["#"],["-",9],["#"]]} yields [8,1,"unknown",4,"conflict",0,4].""",
    "rect": """Computational geometry. Input {"rects":[[x0,y0,x1,y1],...]}, endpoints signed integers up to 10^12, x0<=x1 and y0<=y1. Ignore zero-area rectangles. Return [area, perimeter] of their union as exact integers. Perimeter counts boundaries of holes, not shared edges or overlapping interiors; touching only at a point shares no edge. Duplicates possible. Up to 160000 rectangles; must be O(n log n), including coincident sweep events. Example {"rects":[[0,0,2,2],[2,0,3,1]]} yields [5,10].""",
    "rope": """Mutable sequence of affine functions modulo 998244353. Input {"a":[[a,b],...],"ops":[...]}; pair means f(x)=a*x+b. All indices are zero-based, ranges half-open, empty ranges legal. Ops: ["i",pos,a,b] insert before pos (len allowed); ["d",l,r] delete range; ["r",l,r] reverse range; ["c",l,r,s,t] replace each f in range by g∘f∘g^-1 where g(x)=s*x+t, s nonzero mod P; ["m",l,r,k] cut range and insert before position k in the remaining sequence; ["q",l,r,x] apply functions to x from left to right and append resulting integer mod P. Values may be negative. Return list of answers. Initial length + op count <=160000. Expected O(log n) per operation (modular inversion allowed). Example {"a":[[2,1],[3,2]],"ops":[["q",0,2,0],["r",0,2],["q",0,2,0],["q",1,1,-1]]} yields [5,5,998244352].""",
    "assign": """Optimal assignment with a canonical tie-break. Input {"cost":[[c00,c01,...],...]}, rectangular n×m (0<=n<=m<=260); null means forbidden; signed integer costs within ±10^12. Assign every row a distinct allowed column. Return null if impossible, otherwise [minimum_total_cost, [column_for_row_0,...]] where among minimum-cost solutions the column vector is lexicographically smallest (zero-based). Empty input returns [0,[]]. Must scale on dense tie-heavy rectangular matrices, not enumerate matchings or solve a new full assignment per candidate. Example {"cost":[[0,0,0],[0,null,null]]} yields [0,[1,0]].""",
}


def parity(r):
    for _ in range(36):
        n = r.randrange(1, 13)
        edges, ops, out = {}, [], []
        for _ in range(210):
            k = r.randrange(5)
            if k == 0:
                e = r.randrange(24)
                if e not in edges:
                    edges[e] = edge = (r.randrange(n), r.randrange(n), r.randrange(2))
                    ops.append(["+", e, *edge])
            elif k == 1 and edges:
                e = r.choice(list(edges))
                ops.append(["-", e]); del edges[e]
            else:
                adj = defaultdict(list)
                for u, v, p in edges.values():
                    adj[u].append((v, p)); adj[v].append((u, p))
                color, comp, bad = {}, {}, set()
                roots = 0
                for u in range(n):
                    if u in color:
                        continue
                    roots += 1
                    color[u], comp[u] = 0, u
                    queue = [u]
                    for x in queue:
                        for y, p in adj[x]:
                            if y not in color:
                                color[y], comp[y] = color[x] ^ p, u
                                queue.append(y)
                            elif color[y] != color[x] ^ p:
                                bad.add(u)
                if k == 4:
                    ops.append(["#"]); out.append(0 if bad else pow(2, roots, MOD))
                else:
                    u, v = r.randrange(n), r.randrange(n)
                    ops.append(["?", u, v])
                    out.append("unknown" if comp[u] != comp[v] else "conflict" if comp[u] in bad else color[u] ^ color[v])
        yield {"n": n, "ops": ops}, out
    n = 38000
    ops = [["+", i, i, i+1, i % 2] for i in range(n-1)]
    out = []
    for i in range(0, n-1, 2):
        ops.extend((["?", i, n-1], ["-", i], ["?", i, n-1], ["#"]))
        out.extend((((n-1)//2 - i//2) % 2, "unknown", pow(2, i//2+2, MOD)))
    yield {"n": n, "ops": ops}, out


def rect(r):
    for _ in range(55):
        rects, cells = [], set()
        for _ in range(r.randrange(36)):
            a, b = sorted(r.choices(range(-9, 10), k=2))
            c, d = sorted(r.choices(range(-9, 10), k=2))
            rects.append([a,c,b,d]); cells.update((x,y) for x in range(a,b) for y in range(c,d))
        yield {"rects": rects}, [len(cells), sum((x+dx,y+dy) not in cells for x,y in cells for dx,dy in ((1,0),(-1,0),(0,1),(0,-1)))]
    n = 70000
    yield {"rects": [[i,-i,i+1,i+1] for i in range(n)]}, [n*n, 6*n-2]
    yield {"rects": [[-10**12,-10**12,10**12,10**12]]}, [4*10**24,8*10**12]


def rope(r):
    def val():
        return r.randrange(-10**12,10**12)
    for _ in range(40):
        initial = [[val(), val()] for i in range(r.randrange(16))]
        a, ops, out = initial[:], [], []
        for i in range(200):
            k = r.choice("iiidrcmq")
            l, h = sorted(r.choices(range(len(a)+1), k=2))
            if k == "i":
                b,c = val(), val(); ops.append([k,l,b,c]); a.insert(l,[b,c])
            elif k == "d":
                ops.append([k,l,h]); del a[l:h]
            elif k == "r":
                ops.append([k,l,h]); a[l:h] = a[l:h][::-1]
            elif k == "c":
                s,t = r.randrange(1,MOD),val(); ops.append([k,l,h,s,t])
                a[l:h] = [(b,(s*c+(1-b)*t)%MOD) for b,c in a[l:h]]
            elif k == "m":
                moved = a[l:h]; del a[l:h]; p = r.randrange(len(a)+1)
                ops.append([k,l,h,p]); a[p:p] = moved
            else:
                x = val(); ops.append([k,l,h,x]); x %= MOD
                for b,c in a[l:h]:
                    x = (b*x+c)%MOD
                out.append(x)
        yield {"a": initial, "ops": ops}, out
    n = 44000
    ops, out = [], []
    for t in range(36000):
        l,h = t%10000,n-t%10000
        if t%3 == 0:
            ops.append(["c",l,h,1,t])
        elif t%3 == 1:
            ops.append(["r",l,h])
        else:
            ops.append(["q",l,h,t]); out.append((t+7*(h-l))%MOD)
    yield {"a": [[1,7]]*n, "ops": ops}, out


def assign(r):
    for _ in range(78):
        n = r.randrange(7); m = r.randrange(n,9)
        c = [[r.choice([None,-2,-1,0,0,1,2]) for _ in range(m)] for _ in range(n)]
        best = None
        for cols in permutations(range(m),n):
            costs = [c[i][j] for i,j in enumerate(cols)]
            if None not in costs:
                cand = [sum(costs),list(cols)]
                if best is None or cand < best:
                    best = cand
        yield {"cost":c}, best
    n,m = 225,260
    bias = [r.randrange(-10**12,10**12) for _ in range(n)]
    yield {"cost": [[v]*m for v in bias]}, [sum(bias),list(range(n))]
    yield {"cost": [[int(i+j>=n-1)*-1 for j in range(n)] for i in range(n)]}, [-n,list(reversed(range(n)))]


GENERATORS = {"parity": parity, "rect": rect, "rope": rope, "assign": assign}


def cases(task):
    return list(GENERATORS[task](random.Random(0x5BD173)))


EXTRA = {
    "mst": """Classify edges of a minimum spanning forest. Input {"n":n,"edges":[[u,v,w],...]}, undirected multigraph, self-loops allowed, signed weights, <=180000 vertices and edges. Each connected component must be spanned. Return one string per original edge: "all", "some" or "none" according to its membership across all minimum spanning forests. Require O((n+m) log(n+m)) time. Example {"n":3,"edges":[[0,1,1],[0,1,1],[1,2,2],[0,2,3]]} gives ["some","some","all","none"].""",
    "subseq": """Return the k-th distinct nonempty subsequence of a string in increasing lexicographic order (a prefix comes before its extensions), or null if too few. Input {"s":lowercase ASCII string,"k":positive decimal string}. len(s)<=180000, k<=10^18. Output the subsequence as a JSON string, not its indices. Example s="aba", k="4" gives "aba".""",
    "xor": """Input {"a":[...],"queries":[[l,r,k],...]}. a entries are unsigned 30-bit integers, ranges [l,r) are nonempty and zero-based. For each query compute the k-th smallest DISTINCT XOR of a subset of that range (empty subset is allowed and k is zero-based), or null if not enough. Return the list of answers. len(a), len(queries)<=100000, 0<=k<=2^30. Aim for near-linear time up to factors polynomial in 30; enumerating subsets is not viable. Example {"a":[5,3,6],"queries":[[0,3,0],[0,3,2],[0,3,4]]} gives [0,5,null].""",
    "schedule": """Input {"jobs":[[start,end,profit],...],"k":k}. Intervals are half-open, start strictly less than end. Select a subset maximizing sum of profits subject to at most k overlapping selected jobs at any time. Duplicate jobs are separate. Return the maximum profit as an integer; selecting nothing is allowed. Up to 24000 jobs, k<=16, signed integer endpoints and profits up to 10^12. Target O(k*n*log n) up to constants. Example {"jobs":[[0,3,4],[0,1,3],[1,3,3]],"k":1} gives 6.""",
    "pal": """Input {"s":lowercase ASCII string,"ranges":[[l,r],...]}, nonempty zero-based half-open ranges. For each range return the number of palindromic contiguous substrings fully inside it, counting occurrences rather than distinct text. Return a list of exact integers. len(s), len(ranges)<=160000. Target subquadratic time with polylogarithmic overhead per index/query. Example {"s":"abba","ranges":[[0,4],[1,3],[0,2]]} gives [6,3,2].""",
    "tree": """Input {"n":n,"edges":[[u,v,w],...],"lo":lo,"hi":hi}. A connected undirected tree on 0..n-1, 1<=n<=140000, edge weights in [-10^9,10^9], and lo<=hi. Return the number of unordered pairs of distinct vertices whose unique path has total weight in [lo,hi]. Target O(n log^2 n); negative edge weights cannot be pruned using monotonicity. Example {"n":3,"edges":[[0,1,4],[1,2,-2]],"lo":-2,"hi":2} gives 2.""",
}


def mst(r):
    from itertools import combinations
    for _ in range(38):
        n = r.randrange(1,8)
        e = [(r.randrange(n),r.randrange(n),r.randrange(-2,3)) for _ in range(r.randrange(13))]
        def forest(ids):
            p = list(range(n))
            def find(x):
                while p[x] != x:
                    x = p[x]
                return x
            count = 0
            for i in ids:
                a,b,_ = e[i]; a,b = find(a),find(b)
                if a != b:
                    p[a] = b; count += 1
            return count
        best, winners = None, []
        for ids in combinations(range(len(e)),forest(range(len(e)))):
            if forest(ids) != len(ids):
                continue
            w = sum(e[i][2] for i in ids)
            if best is None or w < best:
                best, winners = w, []
            if w == best:
                winners.append(set(ids))
        yield dict(n=n,edges=e), ["all" if all(i in s for s in winners) else "some" if any(i in s for s in winners) else "none" for i in range(len(e))]
    n = 65000
    yield dict(n=n,edges=[[i,i+1,0] for i in range(n-1)] + [[0,n-1,0],[0,1,1]]), ["some"]*n+["none"]


def subseq(r):
    for _ in range(55):
        s = ''.join(r.choices('abcz',k=r.randrange(14)))
        seq = {''}
        for c in s:
            seq |= {t+c for t in seq}
        seq = sorted(seq)
        k = r.randrange(1,len(seq)+4)
        yield dict(s=s,k=str(k)), seq[k] if k<len(seq) else None
    yield dict(s='z'*175000,k='170031'), 'z'*170031
    yield dict(s='a'*90000+'b'*80000,k='90001'), 'a'*90000+'b'


def xor(r):
    for _ in range(23):
        a = r.choices(range(1<<r.randrange(1,13)),k=r.randrange(1,24))
        q, out = [], []
        for _ in range(80):
            l = r.randrange(len(a)); h = r.randrange(l+1,len(a)+1)
            vals = {0}
            for v in a[l:h]:
                vals |= {x^v for x in vals}
            k = r.randrange(len(vals)+3); q.append([l,h,k]); out.append(sorted(vals)[k] if k<len(vals) else None)
        yield dict(a=a,queries=q),out
    n = 75000
    q = [[i%3000,n-i%3000, (i*7919) % (1<<30)] for i in range(n)]
    yield dict(a=[1<<(i%30) for i in range(n)],queries=q), [k for _,_,k in q]


def schedule(r):
    for _ in range(40):
        jobs = [(a:=r.randrange(-4,7), a+r.randrange(1,6),r.randrange(-3,17)) for _ in range(r.randrange(11))]
        k = r.randrange(5)
        best = 0
        for mask in range(1<<len(jobs)):
            chosen = [j for i,j in enumerate(jobs) if mask>>i&1]
            if all(sum(x<=a<y for x,y,_ in chosen)<=k for a,_,_ in chosen):
                best = max(best,sum(p for _,_,p in chosen))
        yield dict(jobs=jobs,k=k),best
    n = 11000
    yield dict(jobs=[[i,i+n,i+1] for i in range(n)] + [[n+i,2*n+i,i+1] for i in range(n)],k=12), 2*sum(range(n-11,n+1))


def pal(r):
    for _ in range(36):
        s = ''.join(r.choices('aabbcc',k=r.randrange(1,75)))
        q, out = [], []
        for _ in range(50):
            l = r.randrange(len(s)); h = r.randrange(l+1,len(s)+1)
            q.append([l,h]); out.append(sum(s[i:j]==s[i:j][::-1] for i in range(l,h) for j in range(i+1,h+1)))
        yield dict(s=s,ranges=q),out
    n = 90000
    q = [[i%13000,n-i%13000] for i in range(50000)]
    yield dict(s='a'*n,ranges=q), [(h-l)*(h-l+1)//2 for l,h in q]
    q = [[i%13000,n-i%13000] for i in range(50000)]
    yield dict(s='ab'*(n//2),ranges=q), [((h-l+1)//2)*((h-l+2)//2) for l,h in q]


def tree(r):
    for _ in range(50):
        n = r.randrange(1,70)
        e = [[r.randrange(i),i,r.randrange(-18,20)] for i in range(1,n)]
        lo,hi = sorted(r.choices(range(-60,61),k=2)); adj = [[] for _ in range(n)]; count = 0
        for u,v,w in e:
            adj[u].append((v,w)); adj[v].append((u,w))
        for u in range(n):
            todo = [(u,-1,0)]
            for x,p,d in todo:
                count += x>u and lo<=d<=hi
                todo.extend((y,x,d+w) for y,w in adj[x] if y!=p)
        yield dict(n=n,edges=e,lo=lo,hi=hi),count
    n = 80000
    yield dict(n=n,edges=[[i,i+1,(-1)**i] for i in range(n-1)],lo=0,hi=0), 2*(n//2)*(n//2-1)//2


TASKS.update(EXTRA)
GENERATORS.update(dict(mst=mst, subseq=subseq, xor=xor, schedule=schedule, pal=pal, tree=tree))
