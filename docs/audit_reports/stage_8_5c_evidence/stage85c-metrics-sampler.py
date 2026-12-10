import json,time,urllib.request
from pathlib import Path
from datetime import datetime,timezone
stop=Path('.tmp/stage85c-growth-endurance.stop')
end=time.monotonic()+4200
with Path('.tmp/stage85c-endurance-metrics.jsonl').open('x',encoding='utf-8') as f:
 while time.monotonic()<end and not stop.exists():
  row={'utc':datetime.now(timezone.utc).isoformat(),'roles':{}}
  for role,port in [('api1',28082),('api2',28084),('worker1',28085),('worker2',28086)]:
   try:
    with urllib.request.urlopen(f'http://127.0.0.1:{port}/metrics',timeout=2) as r: row['roles'][role]=r.read(1048576).decode()
   except Exception as e: row['roles'][role]={'error':type(e).__name__}
  f.write(json.dumps(row)+'\n');f.flush()
  for _ in range(60):
   if stop.exists() or time.monotonic()>=end: break
   time.sleep(1)
