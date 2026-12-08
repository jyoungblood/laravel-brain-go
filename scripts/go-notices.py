#!/usr/bin/env python3
"""Preserve license texts for modules linked into the standalone Go executable."""
import json,pathlib,subprocess


def require(condition, message):
    if not condition:
        raise SystemExit(message)

root=pathlib.Path(__file__).resolve().parent.parent
raw=subprocess.check_output(['go','list','-deps','-json','./cmd/laravel-brain'],cwd=root,text=True)
decoder=json.JSONDecoder();modules={};at=0
while at<len(raw):
 while at<len(raw) and raw[at].isspace():at+=1
 if at==len(raw):break
 package,end=decoder.raw_decode(raw,at);at=end
 module=package.get('Module')
 if module and not module.get('Main'):modules[module['Path']]=module
out=['Third-party Go module notices\n\nGenerated from the packages linked into cmd/laravel-brain.\nGo standard library: https://go.dev/LICENSE\n']
goroot=pathlib.Path(subprocess.check_output(['go','env','GOROOT'],text=True).strip())
out.append('\n--- Go runtime and standard library LICENSE ---\n'+(goroot/'LICENSE').read_text())
for name,module in sorted(modules.items()):
 directory=pathlib.Path(module['Dir'])
 licenses=[p for p in directory.iterdir() if p.is_file() and p.name.upper().split('.')[0] in ('LICENSE','LICENCE','COPYING','NOTICE')]
 require(licenses, f'Missing license notice for {name}')
 out.append(f'\n{"="*72}\n{name} {module["Version"]}\n')
 for license in sorted(licenses):out.append(f'\n--- {license.name} ---\n'+license.read_text(errors='replace'))
(root/'docs/THIRD-PARTY-GO.txt').write_text('\n'.join(out)+'\n')
print(f'Preserved license texts for {len(modules)} linked Go modules.')
