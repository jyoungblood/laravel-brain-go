#!/usr/bin/env python3
"""Validate individual original-case evidence. Missing mappings always remain pending."""
import argparse, collections, json, pathlib, re, sys
from go_test_results import passing_tests
def require(condition, message):
 if not condition:
  print('NOT COMPLETE: '+str(message), file=sys.stderr)
  raise SystemExit(1)

root=pathlib.Path(__file__).resolve().parent.parent
parser=argparse.ArgumentParser()
parser.add_argument('--require-complete',action='store_true')
parser.add_argument('--test-results',type=pathlib.Path)
parser.add_argument('--upstream',type=pathlib.Path)
parser.add_argument('--write',action='store_true',help='reconcile reviewed disposition files into inventory')
args=parser.parse_args()
path=root/'docs/upstream-case-inventory.json'
ledger=json.loads(path.read_text())
require(ledger['baseline']=='07df09a40269db5bdac7ec242141bb825eae4e51', "Case evidence validation failed: ledger['baseline']=='07df09a40269db5bdac7ec242141bb825eae4e51'")
if args.upstream:
 import hashlib,subprocess
 baseline=json.loads((root/'docs/baseline.json').read_text())
 require(subprocess.check_output(['git','rev-parse','HEAD'],cwd=args.upstream,text=True).strip()==baseline['commit'], "Case evidence validation failed: subprocess.check_output(['git','rev-parse','HEAD'],cwd=args.upstream,text=True).strip()==baseline['commit']")
 actual={str(p.relative_to(args.upstream)):hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted((args.upstream/'tests').rglob('*.php'))}
 require(actual==baseline['testHashes'], 'Pinned upstream tests changed')
cases={(c['file'],c['case']):c for c in ledger['cases']}
require(len(cases)==len(ledger['cases'])==910, "Case evidence validation failed: len(cases)==len(ledger['cases'])==910")
mapped={}
for disposition in sorted((root/'docs').glob('dispositions-*.json')):
 for row in json.loads(disposition.read_text()):
  key=(row['file'],row['case'])
  require(key in cases, f'Unknown upstream case: {key}')
  require(key not in mapped, f'Duplicate disposition: {key}')
  require(row['status'] in ('covered','not-applicable','pending'), row)
  require(row.get('reason'), row)
  if row['status']!='pending':
   require(row.get('evidence') and (root/row['evidence']).is_file(), row)
  if row['status']=='covered':
   require(row.get('test'), row)
   test=row['test'].split('.')[-1].split('/')[0]
   source=(root/row['evidence']).read_text()
   require(re.search(r'func\s+'+re.escape(test)+r'\s*\(\s*\w+\s+\*testing\.T\s*\)',source), f'Missing actual Go test: {row}')
  mapped[key]=row
resolved=[]
for key,original in cases.items():
 row={k:v for k,v in original.items() if k in ('file','case','line','runs')}
 row.update(mapped.get(key,{'status':'pending','reason':'Go behavior mapping has not yet been reviewed.'}))
 resolved.append(row)
counts=collections.Counter(c['status'] for c in resolved)
if args.test_results:
 try:
  passed=passing_tests(args.test_results)
 except ValueError as error:
  require(False,str(error))
 for row in resolved:
  if row['status']=='covered':
   directory=pathlib.PurePosixPath(row['evidence']).parent.as_posix()
   package='github.com/jyoungblood/laravel-brain-go'+('/'+directory if directory!='.' else '')
   required=package+'.'+row['test'].split('.',1)[1]
   require(required in passed, f'Coverage test did not pass in its source package: {required}')
if args.write:
 ledger['cases']=resolved
 path.write_text(json.dumps(ledger,indent=2)+'\n')
print(f'Pinned PHP cases: {len(resolved)}; Go covered: {counts["covered"]}; reviewed inapplicable: {counts["not-applicable"]}; pending: {counts["pending"]}')
if args.require_complete and counts['pending']:
 print('NOT COMPLETE: applicable-case audit still has pending work.',file=sys.stderr)
 sys.exit(1)
