#!/usr/bin/env python3
"""Write distribution notices for Go and browser libraries from the locked build."""
from pathlib import Path
import subprocess, json
root=Path(__file__).resolve().parents[1]
files=[]
def include(name, directory):
    licenses=sorted(p for p in directory.iterdir() if p.is_file() and (p.stem.lower() in ['license','licence','copying','notice'] or p.name.startswith('LICENSE-')))
    if not licenses:
        print("Check notices for",name)
        return
    for p in licenses:
        files.append((name+' · '+p.name, p.read_text(encoding='utf-8', errors='replace')))
def go(*args):
    return subprocess.check_output(['go',*args],cwd=root,text=True).strip()
goroot=Path(go('env','GOROOT')).resolve()
include('Go '+go('env','GOVERSION'),goroot if (goroot/'LICENSE').exists() else goroot.parent)
for line in sorted(set(go('list','-deps','-f','{{with .Module}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}','./cmd/pal-console').splitlines())):
    if not line or line.startswith('palconsole@'): continue
    name,directory=line.split(' ',1)
    include(name,Path(directory))
for pkg in ['@lucide/vue','vue','@vue/runtime-core','@vue/runtime-dom','@vue/reactivity','@vue/shared','dijkstrajs','qrcode']:
    p=root/'web/node_modules'/pkg
    include(pkg+'@'+json.loads((p/'package.json').read_text())['version'],p)
(root/'licenses/third-party.txt').write_text('\n\n'.join(n+'\n'+'-'*60+'\n'+'\n'.join(line.rstrip() for line in s.splitlines()).strip() for n,s in files)+'\n')
