"""Export closed Stage C evidence; preserve source bytes and reject credential leaks."""
from pathlib import Path
import hashlib,gzip,json,shutil,os
from datetime import datetime,timezone
root=Path('.tmp');out=Path('docs/audit_reports/stage_8_5c_evidence')
if out.exists():raise SystemExit('Refuse evidence overwrite')
out.mkdir()
private=dict(line.split('=',1) for line in (root/'stage85b.env').read_text().splitlines() if '=' in line)
needles=[v.encode(encoding) for k,v in private.items() if v and len(v)>=8 and any(x in k for x in ['SECRET','PASSWORD','TOKEN']) for encoding in ['utf-8','utf-16-le','utf-16-be']]
def digest(path):
 h=hashlib.sha256()
 with path.open('rb') as f:
  for chunk in iter(lambda:f.read(1024*1024),b''):h.update(chunk)
 return h.hexdigest()
def safe(path):
 tail=b'';keep=max(map(len,needles),default=1)
 with path.open('rb') as f:
  for chunk in iter(lambda:f.read(1024*1024),b''):
   combined=tail+chunk
   if any(n in combined for n in needles):return False
   tail=combined[-keep:]
 return True
candidates=set(root.glob('stage85c*'));files=[]
for candidate in candidates:
 if candidate.is_dir():files.extend(p for p in candidate.rglob('*') if p.is_file())
 elif candidate.is_file():files.append(candidate)
files.append(root/'Dockerfile.stage85c-race')
entries=[]
for source in sorted(set(files)):
 if not source.exists() or '__pycache__' in source.parts:continue
 if source.suffix.lower()=='.env':
  entries.append({'source':source.as_posix(),'stored':None,'qualification':'private environment excluded entirely'})
  continue
 if source.suffix.lower() in ['.exe','.pprof','.zip','.dump']:
  entries.append({'source':source.as_posix(),'source_sha256':digest(source),'source_bytes':source.stat().st_size,'stored':None,'qualification':'private local binary/profile/env excluded; never export env content'})
  continue
 if not safe(source):raise SystemExit('Credential scan rejected export: '+str(source))
 before=source.stat();relative=source.relative_to(root);destination=out/relative
 compressed=source.stat().st_size>262144 and source.suffix in ['.json','.jsonl','.log','.cover','.txt','.err']
 if compressed:destination=destination.with_name(destination.name+'.gz')
 destination.parent.mkdir(parents=True,exist_ok=True)
 source_hash=digest(source)
 if compressed:
  with source.open('rb') as src,destination.open('wb') as dst:
   with gzip.GzipFile(fileobj=dst,mode='wb',mtime=0) as archive:shutil.copyfileobj(src,archive,1024*1024)
 else:shutil.copyfile(source,destination)
 after=source.stat()
 if before.st_size!=after.st_size or before.st_mtime_ns!=after.st_mtime_ns:raise SystemExit('Source changed during evidence copy: '+str(source))
 entries.append({'source':source.as_posix(),'source_sha256':source_hash,'source_bytes':before.st_size,'stored':destination.relative_to(out).as_posix(),'stored_sha256':digest(destination),'stored_bytes':destination.stat().st_size,'encoding':'gzip-original-bytes' if compressed else 'original-bytes'})
for entry in entries:
 if entry['source'].startswith('.tmp/stage85c-fault-worker_kill/') and entry['source'].split('/')[-1] in ['benchmark.log','benchmark.err','sampler.log','sampler.err','reset.log','start.log']:
  entry['qualification']='Stale prior global output copied by the first controller; this preflight-rejected case injected no fault and produced no workload result.'
manifest={'created_utc':datetime.now(timezone.utc).isoformat(),'scope':'Stage C local synthetic evidence, including failed/partial attempts; no env/executable/profile/dump content exported. Historical B.1/B.2/B.3 artifacts remain unchanged. Private binary hashes are provenance only.','files':entries}
(out/'manifest.json').write_text(json.dumps(manifest,indent=2)+'\n')
print(json.dumps({'files':len(entries),'stored_bytes':sum(e.get('stored_bytes',0) for e in entries),'manifest':str(out/'manifest.json')}))
