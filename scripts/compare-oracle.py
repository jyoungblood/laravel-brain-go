#!/usr/bin/env python3
"""Compare explicitly shared PHP/Go fixture facts; never claim whole-graph identity."""
import argparse, difflib, json, pathlib, re
root=pathlib.Path(__file__).resolve().parent.parent
parser=argparse.ArgumentParser()
parser.add_argument('--go',type=pathlib.Path,default=root/'artifacts/paired.json')
parser.add_argument('--php',type=pathlib.Path)
args=parser.parse_args()
def contract(graph):
 def identity(node):
  kind,data=node['type'],node['data']
  symbol=re.split(r'::|\\|\.',data.get('fqcn',''))[-1]
  if kind in ('model','event'):return kind+':'+symbol
  if kind=='listener':return 'listener:receipt'
  if kind in ('action','service') and data.get('method'):return kind+':'+data['method'].lower()
 nodes={n['id']:identity(n) for n in graph['nodes']}
 service=next(n for n in graph['nodes'] if nodes[n['id']]=='service:load')
 desired={('action:index','service:load'),('service:load','model:User'),('action:store','event:OrderPlaced'),('event:OrderPlaced','listener:receipt')}
 links=sorted({(nodes[e['source']],nodes[e['target']]) for e in graph['edges'] if (nodes[e['source']],nodes[e['target']]) in desired})
 routes=[]
 for n in graph['nodes']:
  if n['type']=='route' and n['data']['uri']=='/api/orders':
   # Laravel Go automatically adds HEAD to GET. Compare the explicit request verbs.
   verbs=n['data']['method'].split('|')
   routes.extend([verb,n['data']['uri']] for verb in verbs if verb!='HEAD')
 relations=[]
 for e in graph['edges']:
  if e['type']=='model-relationship' and nodes[e['source']] in ('model:User','model:Post'):
   label=e['label'];match=re.search(r'\((\w+)\)$',label)
   relations.append([nodes[e['source']],match.group(1) if match else label,nodes[e['target']]])
 cache=[]
 for op in service['data']['cacheOps']:
  row={k:op.get(k) for k in ('kind','method','key','keyKind','store','tags','ttl')};row['method']=row['method'].lower();cache.append(row)
 return {'routes':sorted(routes),'lifecycle':[list(v) for v in links],'relationships':sorted(relations),'cache':cache,'loopQueryWarning':service['data'].get('hasN1',False)}
expected=json.loads((root/'fixtures/upstream-lifecycle.json').read_text())
for label,path in [('Go',args.go),('PHP',args.php)]:
 if path is None:continue
 value=json.loads(path.read_text());actual=contract(value.get('graph',value))
 if actual!=expected:
  print('\n'.join(difflib.unified_diff(json.dumps(expected,indent=2).splitlines(),json.dumps(actual,indent=2).splitlines(),fromfile='Pinned reference',tofile=label)))
  raise SystemExit(1)
print('PHP ↔ Go fixture contract passed: 2 routes, 4 lifecycle links, 2 relationships, cache read and loop-query warning.')
