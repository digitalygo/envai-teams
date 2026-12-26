import argparse, gzip, hashlib, io, json, socket, subprocess, sys, tarfile, tempfile, time
from pathlib import Path
from types import SimpleNamespace
import importlib.util
parser = argparse.ArgumentParser()
parser.add_argument("--crane", required=True, type=Path)
parser.add_argument("--trivy", required=True, type=Path)
args = parser.parse_args()
spec=importlib.util.spec_from_file_location('publish',Path(__file__).resolve().parent.parent/'docker-publish.py')
helper=importlib.util.module_from_spec(spec);sys.modules[spec.name]=helper;spec.loader.exec_module(helper)
crane=args.crane.resolve(strict=True)
trivy=args.trivy.resolve(strict=True)
base='ghcr.io/example/envai-teams';stage=base+'-staging';sha='ab'*20
def create(layout, payload):
    blobs=layout/'blobs/sha256';blobs.mkdir(parents=True)
    (layout/'oci-layout').write_text('{"imageLayoutVersion":"1.0.0"}')
    def blob(data,typ):
        if not isinstance(data,bytes):data=json.dumps(data,separators=(',',':')).encode()
        digest=hashlib.sha256(data).hexdigest();(blobs/digest).write_bytes(data)
        return {'mediaType':typ,'digest':'sha256:'+digest,'size':len(data)}
    tar=io.BytesIO()
    with tarfile.open(fileobj=tar,mode='w') as archive:
        info=tarfile.TarInfo('app/config.env');info.size=len(payload);info.mode=0o644
        archive.addfile(info,io.BytesIO(payload))
    raw=tar.getvalue()
    layer=blob(gzip.compress(raw,mtime=0),'application/vnd.oci.image.layer.v1.tar+gzip')
    config=blob({'architecture':'amd64','os':'linux','config':{'Env':['PATH=/usr/bin']},'rootfs':{'type':'layers','diff_ids':['sha256:'+hashlib.sha256(raw).hexdigest()]},'history':[{'created_by':'synthetic fixture'}]},'application/vnd.oci.image.config.v1+json')
    manifest=blob({'schemaVersion':2,'mediaType':'application/vnd.oci.image.manifest.v1+json','config':config,'layers':[layer]},'application/vnd.oci.image.manifest.v1+json')
    (layout/'index.json').write_text(json.dumps({'schemaVersion':2,'manifests':[manifest]}))
    return manifest['digest']
def scan(layout,cache,out):
    return subprocess.run([str(trivy),'image','--input',str(layout),'--cache-dir',str(cache),'--scanners','secret','--image-config-scanners','secret','--severity','UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL','--exit-code','1','--format','json','--output',str(out)],capture_output=True,text=True)
with tempfile.TemporaryDirectory(prefix='envai-private-staging-fixture-') as t:
    tmp=Path(t)
    s=socket.socket();s.bind(('127.0.0.1',0));port=s.getsockname()[1];s.close()
    host=f'127.0.0.1:{port}'
    log=(tmp/'registry.log').open('w')
    proc=subprocess.Popen([str(crane),'registry','serve','--address',host],stdout=log,stderr=log)
    try:
        for i in range(50):
            try:
                with socket.create_connection(('127.0.0.1',port),.1):break
            except OSError:time.sleep(.1)
        else:raise RuntimeError('loopback registry did not start')
        metadata={'id':401,'name':'envai-teams-staging','package_type':'container','visibility':'private','owner':{'login':'example'},'repository':{'full_name':'example/envai-teams'}}
        calls=[]
        def runner(cmd,**kwargs):
            calls.append(cmd)
            if cmd[0]=='gh':
                return SimpleNamespace(returncode=0,stdout=json.dumps(metadata),stderr='')
            assert cmd[0]=='crane'
            actual=[str(crane)]+[v.replace('ghcr.io/',host+'/') for v in cmd[1:]]
            result=subprocess.run(actual,capture_output=True,text=True)
            result.stdout=result.stdout.replace(host+'/','ghcr.io/')
            return result
        evidence={}
        for c in helper.EXPECTED_COMPONENTS:
            layout=tmp/c;d=create(layout,f'APP_COMPONENT={c}\n'.encode())
            assert helper.verify_oci_layout(str(layout),d)==d
            r=scan(layout,tmp/'cache',tmp/(c+'.json'))
            assert r.returncode==0,(c,r.returncode,r.stderr)
            check=helper.stage_scanned_layout(image_base=base,layout=str(layout),digest=d,runner=runner)
            evidence[c]=helper.BuildEvidence(c,base+'-'+c,d,'v1.2.3',sha)
            print('PASS local OCI scan and stage',c,check.digest)
        bad=tmp/'bad';bad_digest=create(bad,b'GITHUB_TOKEN=' + b'gh' + b'p_' + bytes(range(65,91)) + b'0123456789' + b'\nAWS_ACCESS_KEY_ID=' + b'AK' + b'IA' + b'ABCDEF0123456789' + b'\nPRIVATE_KEY=' + b'-----BEGIN ' + b'RSA PRIVATE KEY-----\nNOT_A_REAL_PRIVATE_KEY\n' + b'-----END ' + b'RSA PRIVATE KEY-----\n')
        helper.verify_oci_layout(str(bad),bad_digest)
        r=scan(bad,tmp/'cache-secret',tmp/'bad.json')
        assert r.returncode==1,(r.returncode,r.stderr)
        assert any(x.get('Secrets') for x in json.loads((tmp/'bad.json').read_text()).get('Results',[])), 'Trivy did not detect synthetic credential pattern'
        print('PASS synthetic secret fails exact OCI input scan before upload')
        helper.prepare_staged_promotion(evidence,image_base=base,release_tag='v1.2.3',channel='stable',short_sha=sha[:12],sha=sha,alias_eligible=True,runner=runner)
        refs=helper.promote_images(evidence,release_tag='v1.2.3',channel='stable',short_sha=sha[:12],sha=sha,alias_eligible=True,runner=runner,output_path=str(tmp/'out'))
        assert len(refs)==20
        for c,e in evidence.items():
            for tag in ('1.2.3','1.2.3-'+sha[:12],'1.2','1','latest'):
                assert helper._run_crane(['digest',e.image+':'+tag],runner)==e.digest
        print('PASS all four copies preserve bytes/digest; 20 final release/pin/alias refs verified')
    finally:
        proc.terminate();proc.wait(timeout=10);log.close()
