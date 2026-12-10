from pathlib import Path
from datetime import datetime,timedelta
import json,re,sys
directory=Path(sys.argv[1])
load=lambda p:json.loads(p.read_bytes())
date=lambda s:datetime.fromisoformat(s.replace('Z','+00:00'))
fault=load(directory/'fault.json')['events'][0];restored=date(fault['restoration_step_completed_utc']);began=date(fault['injection_started_utc'])
raw=load(directory/'stage_8_5b_3_readiness_capacity_raw.json')
resources=[json.loads(x) for x in (directory/'stage_8_5b_3_readiness_capacity_resources.jsonl').read_text(encoding='utf-8-sig').splitlines()]
def group(row):
 text=row.get('kafka',{}).get('raw','');state=re.search(r'(?m)^STATE\s+(\S+)',text);members=re.findall(r'rideforge@([a-z0-9]+) \(github.com/segmentio/kafka-go\)-([a-f0-9-]{36})',text)
 return (state.group(1) if state else None,set(members))
before=[r for r in resources if date(r['ended_utc'])<began and group(r)[0]=='Stable']
previous=group(before[-1])[1] if before else set()
after=[r for r in resources if date(r['started_utc'])>=restored]
stable=next((r for r in after if group(r)[0]=='Stable' and len(group(r)[1])==2 and (fault['fault']!='worker_kill' or group(r)[1]!=previous)),None)
reassigned=next((r for r in after if group(r)[0]=='Stable' and len(group(r)[1])==2 and group(r)[1]!=previous),None)
lagzero=next((r for r in after if r.get('kafka',{}).get('total_lag')==0 and group(r)[0]=='Stable' and (fault['fault']!='worker_kill' or group(r)[1]!=previous)),None)
affected=None
if fault['fault'].startswith('worker') and (directory/'processes.txt').exists() and before:
 hostname=next(line.split()[1] for line in (directory/'processes.txt').read_text(encoding='utf-8-sig').splitlines() if 'worker-1-1' in line)
 for line in before[-1].get('kafka',{}).get('raw','').splitlines():
  if line.startswith('ride.events') and hostname in line:affected=int(line.split()[1]);break
def partition(key):
 h=2166136261
 for b in key.encode():h=((h^b)*16777619)&0xffffffff
 signed=h if h<2**31 else h-2**32
 return abs(signed)%2
start=date(raw['measured_start_utc']);cohort=[];received=[]
for r in raw['rides']:
 requested=start+timedelta(seconds=r['index']*60/raw['config']['ride_rate_per_min']+r['schedule_slip_ms']/1000)
 if r['assigned']:
  offer=requested+timedelta(milliseconds=r['request_to_offer_ms'])
  if offer>=restored:received.append((offer,r))
  if offer>=restored and began<=requested<=restored and (affected is None or partition(r['ride_id'])==affected):cohort.append((offer,r))
timeline=[json.loads(x) for x in (directory/'timeline.jsonl').read_text().splitlines()]
ready=next((r for r in timeline if date(r['utc'])>=restored and all(v==200 for v in r['readiness'].values())),None)
claim_samples=[]
for r in timeline:
 if restored-timedelta(seconds=10)<=date(r['utc'])<=restored+timedelta(seconds=20) and r['postgres'].get('exit_code')==0:
  d=json.loads(r['postgres']['stdout']);claim_samples.append(sum(bool(e['claim_token']) and not e['published'] for e in d['outbox'] or []))
out={'method':'Role readiness and group observations are sampled; group bounds use collection start/end. First reported Stable can contain old pre-fault members; reassigned Stable requires changed member identities and is separate. Client receive times reconstructed from saved schedule, observed slip and direct offer latency. kafka-go v0.4.50 Hash uses FNV1a, signed int32 remainder and absolute value; two main partitions unchanged.','fault':fault['fault'],'restoration_step_completed_utc':fault['restoration_step_completed_utc'],'first_all_role_ready_sample_seconds':(date(ready['utc'])-restored).total_seconds() if ready else None,'first_stable_two_member_group_interval_seconds':[(date(stable[k])-restored).total_seconds() for k in ['started_utc','ended_utc']] if stable else None,'first_stable_zero_lag_interval_seconds':[(date(lagzero[k])-restored).total_seconds() for k in ['started_utc','ended_utc']] if lagzero else None,'first_reassigned_stable_two_member_group_interval_seconds':[(date(reassigned[k])-restored).total_seconds() for k in ['started_utc','ended_utc']] if reassigned else None,'worker1_pre_fault_partition':affected,'queued_affected_assigned_ride_count':len(cohort),'first_queued_affected_offer_after_restoration_seconds':(min(x[0] for x in cohort)-restored).total_seconds() if cohort else None,'first_any_offer_after_restoration_seconds':(min(x[0] for x in received)-restored).total_seconds() if received else None,'observed_claimed_unpublished_max_near_fault':max(claim_samples) if claim_samples else None,'requested':raw['requested'],'completed':raw['completed']}
(directory/'recovery-analysis.json').write_text(json.dumps(out,indent=2))
print(json.dumps(out,indent=2))
