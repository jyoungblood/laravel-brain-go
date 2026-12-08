#!/usr/bin/env python3
"""Run catalogue checks on disposable socket-only database servers, never personal data."""
import argparse,json,os,pathlib,subprocess,tempfile,time,urllib.parse


def require(condition, message):
    if not condition:
        raise SystemExit(message)

root=pathlib.Path(__file__).resolve().parent.parent
parser=argparse.ArgumentParser()
parser.add_argument('--mysql-bin',type=pathlib.Path)
parser.add_argument('--postgres-bin',type=pathlib.Path)
parser.add_argument('--binary',type=pathlib.Path,default=root/'artifacts/laravel-brain')
args=parser.parse_args()
require(args.mysql_bin or args.postgres_bin, 'Choose at least one database installation.')
def inspect(driver,dsn,folder):
 output=folder/'catalogue.json'
 env=dict(os.environ,BRAIN_TEST_DATABASE_URL=dsn)
 subprocess.run([str(args.binary.resolve()),'catalogue','--database-driver',driver,'--database-env','BRAIN_TEST_DATABASE_URL','--output',str(output)],env=env,cwd=folder,check=True,timeout=30)
 return json.loads(output.read_text())
if args.mysql_bin:
 bin=args.mysql_bin.resolve()
 with tempfile.TemporaryDirectory(prefix='brain-go-mysql-',dir='/tmp') as directory:
  tmp=pathlib.Path(directory);common=[str(bin/'mysqld'),'--no-defaults',f'--basedir={bin.parent}',f'--datadir={tmp/"data"}']
  subprocess.run(common+['--initialize-insecure',f'--log-error={tmp/"init.log"}'],check=True,timeout=60)
  with (tmp/'stdout.log').open('w') as log:
   server=subprocess.Popen(common+['--skip-networking','--mysqlx=OFF',f'--socket={tmp/"mysql.sock"}',f'--pid-file={tmp/"pid"}',f'--log-error={tmp/"server.log"}'],stdout=log,stderr=log)
   try:
    client=[str(bin/'mysql'),'--no-defaults','--protocol=socket',f'--socket={tmp/"mysql.sock"}','--user=root','--batch','--skip-column-names']
    for _ in range(120):
     if server.poll() is not None:raise RuntimeError((tmp/'server.log').read_text())
     if subprocess.run(client+['-e','SELECT 1'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode==0:break
     time.sleep(.25)
    else:raise RuntimeError('Temporary MySQL startup timed out')
    subprocess.run(client,input="""
CREATE DATABASE brain_fixture;
USE brain_fixture;
CREATE TABLE users(id BIGINT PRIMARY KEY AUTO_INCREMENT,email VARCHAR(255) NOT NULL UNIQUE);
CREATE TABLE posts(id BIGINT PRIMARY KEY,user_id BIGINT NOT NULL,title TEXT,CONSTRAINT posts_user FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE);
INSERT INTO users(email) VALUES('fixture@example.test');
CREATE USER 'brain_reader'@'localhost';
GRANT SELECT ON brain_fixture.* TO 'brain_reader'@'localhost';
""",text=True,check=True)
    c=inspect('mysql',f'brain_reader@unix({tmp/"mysql.sock"})/brain_fixture',tmp)
    require(set(c['tables'])=={'users','posts'}, "Verification failed: set(c['tables'])=={'users','posts'}")
    users,posts=c['tables']['users'],c['tables']['posts']
    require(users['schema']['columns'][0]['autoIncrement'] is True, "Verification failed: users['schema']['columns'][0]['autoIncrement'] is True")
    require(users['schema']['columns'][1]['nullable'] is False, "Verification failed: users['schema']['columns'][1]['nullable'] is False")
    require(any(i['columns']==['email'] and i['unique'] for i in users['schema']['indexes']), "Verification failed: any(i['columns']==['email'] and i['unique'] for i in users['schema']['indexes'])")
    require(posts['schema']['foreignKeys'][0]['columns']==['user_id'], "Verification failed: posts['schema']['foreignKeys'][0]['columns']==['user_id']")
    require(posts['schema']['foreignKeys'][0]['onDelete']=='CASCADE', "Verification failed: posts['schema']['foreignKeys'][0]['onDelete']=='CASCADE'")
    require(users['stats']['tableBytes'] is not None, "Verification failed: users['stats']['tableBytes'] is not None")
    require(subprocess.check_output(client+['-e','SELECT COUNT(*) FROM brain_fixture.users'],text=True).strip()=='1', "Verification failed: subprocess.check_output(client+['-e','SELECT COUNT(*) FROM brain_fixture.users'],text=True).strip()=='1'")
    print('MySQL: read-only schema, indexes, foreign keys, stats and unchanged data passed.',flush=True)
   finally:
    server.terminate()
    try:server.wait(timeout=15)
    except subprocess.TimeoutExpired:server.kill();server.wait()
if args.postgres_bin:
 bin=args.postgres_bin.resolve()
 with tempfile.TemporaryDirectory(prefix='brain-go-pg-',dir='/tmp') as directory:
  tmp=pathlib.Path(directory);data=tmp/'data'
  subprocess.run([str(bin/'initdb'),'-D',str(data),'--auth=trust','--no-locale','--username=brain_admin'],check=True,stdout=subprocess.DEVNULL,timeout=60)
  subprocess.run([str(bin/'pg_ctl'),'-D',str(data),'-l',str(tmp/'server.log'),'-o',f"-k {tmp} -h '' -p 55439",'-w','start'],check=True,stdout=subprocess.DEVNULL,timeout=30)
  client=[str(bin/'psql'),'--no-psqlrc','-h',str(tmp),'-p','55439','-U','brain_admin','--set','ON_ERROR_STOP=1','--quiet','--tuples-only','--no-align']
  try:
   subprocess.run(client+['-d','postgres'],input="CREATE DATABASE brain_fixture; CREATE ROLE brain_reader LOGIN; ALTER ROLE brain_reader SET default_transaction_read_only=on;",text=True,check=True)
   subprocess.run(client+['-d','brain_fixture'],input="""
CREATE TABLE users(tenant_id INTEGER NOT NULL,id INTEGER GENERATED ALWAYS AS IDENTITY,email TEXT NOT NULL DEFAULT 'fixture@example.test',PRIMARY KEY(tenant_id,id));
CREATE UNIQUE INDEX users_email ON users(email);
CREATE INDEX users_lower ON users(lower(email));
CREATE INDEX users_partial ON users(tenant_id) WHERE tenant_id>0;
CREATE INDEX users_covering ON users(id) INCLUDE(email);
CREATE TABLE posts(id BIGSERIAL PRIMARY KEY,tenant_id INTEGER NOT NULL,user_id INTEGER NOT NULL,title TEXT,CONSTRAINT posts_user FOREIGN KEY(tenant_id,user_id) REFERENCES users(tenant_id,id) ON DELETE CASCADE);
CREATE INDEX posts_owner ON posts(tenant_id,user_id);
INSERT INTO users(tenant_id) VALUES(1);
GRANT CONNECT ON DATABASE brain_fixture TO brain_reader;
GRANT USAGE ON SCHEMA public TO brain_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO brain_reader;
""",text=True,check=True)
   dsn='postgresql://brain_reader@/brain_fixture?'+urllib.parse.urlencode({'host':str(tmp),'port':'55439','sslmode':'disable'})
   c=inspect('postgres',dsn,tmp);require(set(c['tables'])=={'users','posts'}, "Verification failed: set(c['tables'])=={'users','posts'}")
   users,posts=c['tables']['users'],c['tables']['posts']
   estimate = subprocess.check_output(client+['-d','brain_fixture','-c',"SELECT reltuples FROM pg_class WHERE oid='users'::regclass"],text=True).strip()
   require(estimate == '-1', 'fresh-table oracle should have no row estimate before ANALYZE')
   require(users['stats']['rows'] is None, 'unavailable PostgreSQL estimate must be null, not a fabricated zero')
   require(users['schema']['columns'][1]['autoIncrement'] is True, "Verification failed: users['schema']['columns'][1]['autoIncrement'] is True")
   require(users['schema']['columns'][2]['nullable'] is False, "Verification failed: users['schema']['columns'][2]['nullable'] is False")
   require(any(i['primary'] and i['columns']==['tenant_id','id'] for i in users['schema']['indexes']), "Verification failed: any(i['primary'] and i['columns']==['tenant_id','id'] for i in users['schema']['indexes'])")
   require(any(i['columns']==[None] for i in users['schema']['indexes']), "Verification failed: any(i['columns']==[None] for i in users['schema']['indexes'])")
   require(any(i['name']=='users_partial' and i['partial'] for i in users['schema']['indexes']), "Verification failed: any(i['name']=='users_partial' and i['partial'] for i in users['schema']['indexes'])")
   require(any(i['name']=='users_covering' and i['columns']==['id'] for i in users['schema']['indexes']), "Verification failed: any(i['name']=='users_covering' and i['columns']==['id'] for i in users['schema']['indexes'])")
   fk=posts['schema']['foreignKeys'][0];require(fk['columns']==['tenant_id','user_id'] and fk['foreignColumns']==['tenant_id','id'] and fk['onDelete']=='CASCADE', "Verification failed: fk['columns']==['tenant_id','user_id'] and fk['foreignColumns']==['tenant_id','id'] and fk['onDelete']=='CASCADE'")
   require(posts['schema']['columns'][0]['autoIncrement'] is True, "Verification failed: posts['schema']['columns'][0]['autoIncrement'] is True")
   require(users['stats']['totalBytes'] is not None and users['stats']['rowsEstimated'] is True, "Verification failed: users['stats']['totalBytes'] is not None and users['stats']['rowsEstimated'] is True")
   require(subprocess.check_output(client+['-d','brain_fixture','-c','SELECT COUNT(*) FROM users'],text=True).strip()=='1', "Verification failed: subprocess.check_output(client+['-d','brain_fixture','-c','SELECT COUNT(*) FROM users'],text=True).strip()=='1'")
   subprocess.run(client+['-d','brain_fixture','-c','ANALYZE users'],check=True)
   analyzed=inspect('postgres',dsn,tmp)['tables']['users']['stats']
   require(analyzed['rows'] == 1 and analyzed['rowsEstimated'] is True, 'available PostgreSQL estimate must remain numeric after ANALYZE')
   print('PostgreSQL: read-only composite/partial/expression/covering indexes, schema, FK, identity and stats passed.',flush=True)
  finally:subprocess.run([str(bin/'pg_ctl'),'-D',str(data),'-m','fast','-w','stop'],check=True,stdout=subprocess.DEVNULL,timeout=30)
