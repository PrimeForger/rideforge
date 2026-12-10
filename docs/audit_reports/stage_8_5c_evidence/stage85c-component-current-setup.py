import subprocess,json
from pathlib import Path
assert not Path('.tmp/stage85c-component-current-schema.sql').exists()
def command(args,input=None):
 r=subprocess.run(args,input=input,capture_output=True,timeout=40)
 if r.returncode:raise RuntimeError('owned fixture setup failed: '+args[0])
 return r.stdout
labels=json.loads(command(['docker','inspect','--format','{{json .Config.Labels}}','rideforge-readiness-postgres-1']))
assert labels['com.docker.compose.project']=='rideforge-readiness'
command(['docker','stop','-t','20','rideforge-readiness-api-1-1','rideforge-readiness-api-2-1','rideforge-readiness-worker-1-1','rideforge-readiness-worker-2-1'])
command(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','postgres','-v','ON_ERROR_STOP=1','-c','CREATE DATABASE stage85c_tests;'])
schema=command(['docker','exec','rideforge-readiness-postgres-1','pg_dump','-U','postgres','-d','rideforge','--schema-only','--no-owner','--no-privileges'])
Path('.tmp/stage85c-component-current-schema.sql').write_bytes(schema)
command(['docker','exec','-i','rideforge-readiness-postgres-1','psql','-U','postgres','-d','stage85c_tests','-v','ON_ERROR_STOP=1'],schema)
command(['docker','compose','--env-file','.tmp/stage85b.env','-p','rideforge-readiness','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml','-f','docker-compose.stage85c.yml','up','-d','--no-deps','redis-tests'])
print('Isolated current component fixtures ready; application roles quiesced.')
