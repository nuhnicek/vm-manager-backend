// Demo-only stand-in for the Proxmox VE API: two nodes with templates and student machines.
// Keeps state in memory, so starting, stopping, cloning and deleting machines works.
// Consoles cannot connect (there is no real VM behind it).
const http = require('http');

const USERS = {
  jan: '7a1d0c2e-1111-4a5b-9c01-000000000001',
  eva: '7a1d0c2e-1111-4a5b-9c01-000000000002',
  petr: '7a1d0c2e-1111-4a5b-9c01-000000000003',
  ucitel: '7a1d0c2e-1111-4a5b-9c01-0000000000aa',
};
const GiB = 1024 ** 3;
let seq = 1;
const tags = (owner, extra = '') => `owner-${USERS[owner]};vm-demo-${seq++}${extra ? ';' + extra : ''}`;
const mac = (id, n) => `BC:24:11:${(id >> 8 & 255).toString(16).padStart(2, '0')}:${(id & 255).toString(16).padStart(2, '0')}:0${n}`.toUpperCase();

const vms = {}; // vmid -> { node, name, status, template, memory, cores, tags, nets: {net0: ...}, ip }
function add(node, vmid, name, opts = {}) {
  vms[vmid] = {
    node, vmid, name, status: opts.status || 'stopped', template: !!opts.template,
    memory: opts.memory || 2048, cores: opts.cores || 2, tags: opts.tags || '',
    nets: opts.nets || { net0: `virtio=${mac(vmid, 0)},bridge=vmbr0` }, ip: opts.ip || '',
    started: Date.now() - Math.floor(Math.random() * 7200e3),
  };
}
add('pve1', 9000, 'tpl-ubuntu-24.04', { template: true });
add('pve1', 9001, 'tpl-kali-2026.1', { template: true, memory: 4096 });
add('pve1', 9002, 'tpl-vyos-router', { template: true, memory: 1024, cores: 1 });
add('pve3', 9003, 'tpl-debian-12', { template: true });
add('pve1', 201, 'jan-kali', { status: 'running', memory: 4096, tags: tags('jan', 'attacker'), ip: 'ip=10.10.1.10/24,gw=10.10.1.1',
  nets: { net0: `virtio=${mac(201, 0)},bridge=vmbr0`, net1: `virtio=${mac(201, 1)},bridge=vmbr1,tag=101` } });
add('pve1', 202, 'jan-ubuntu-server', { status: 'running', tags: tags('jan'), ip: 'ip=10.10.1.20/24,gw=10.10.1.1',
  nets: { net0: `virtio=${mac(202, 0)},bridge=vmbr1,tag=101` } });
add('pve1', 203, 'jan-router', { memory: 1024, cores: 1, tags: tags('jan'),
  nets: { net0: `virtio=${mac(203, 0)},bridge=vmbr0`, net1: `virtio=${mac(203, 1)},bridge=vmbr1,tag=101`, net2: `virtio=${mac(203, 2)},bridge=vmbr1,tag=102` } });
add('pve1', 204, 'eva-kali', { status: 'running', memory: 4096, tags: tags('eva', 'attacker'), ip: 'ip=10.10.2.10/24,gw=10.10.2.1',
  nets: { net0: `virtio=${mac(204, 0)},bridge=vmbr0`, net1: `virtio=${mac(204, 1)},bridge=vmbr1,tag=201` } });
add('pve3', 211, 'eva-dvwa-target', { status: 'running', tags: tags('eva', 'vulnerable;cybersec'), ip: 'ip=10.10.2.50/24',
  nets: { net0: `virtio=${mac(211, 0)},bridge=vmbr1,tag=201` } });
add('pve3', 212, 'petr-ubuntu', { tags: tags('petr') });
add('pve3', 220, 'ucitel-monitoring', { status: 'running', tags: tags('ucitel') });

const nodeOf = (port) => (port === 8007 ? 'pve3' : 'pve1');
const upid = (node, type, id) => `UPID:${node}:0000${(Date.now() % 65535).toString(16).toUpperCase()}:00000000:${Math.floor(Date.now() / 1000).toString(16).toUpperCase()}:${type}:${id}:demo@pve:`;

function vmSummary(v) {
  const running = v.status === 'running';
  const out = {
    vmid: v.vmid, name: v.name, status: v.status, tags: v.tags,
    maxmem: v.memory * 1024 * 1024, mem: running ? Math.floor(v.memory * 1024 * 1024 * 0.45) : 0,
    cpus: v.cores, cpu: running ? 0.07 : 0, maxdisk: 32 * GiB, disk: 0,
    uptime: running ? Math.floor((Date.now() - v.started) / 1000) : 0, qmpstatus: v.status,
  };
  // Like real Proxmox, "template" is only present on templates (go-proxmox treats any value as true).
  if (v.template) out.template = 1;
  return out;
}
function vmConfig(v) {
  const cfg = { name: v.name, memory: v.memory, cores: v.cores, sockets: 1, ostype: 'l26', tags: v.tags, scsi0: `local-lvm:vm-${v.vmid}-disk-0,size=32G` };
  Object.assign(cfg, v.nets);
  if (v.ip) cfg.ipconfig0 = v.ip;
  if (v.template) cfg.template = 1;
  return cfg;
}

function readBody(req) {
  return new Promise((resolve) => {
    let raw = '';
    req.on('data', (c) => (raw += c));
    req.on('end', () => {
      if (!raw) return resolve({});
      try { return resolve(JSON.parse(raw)); } catch {}
      resolve(Object.fromEntries(new URLSearchParams(raw)));
    });
  });
}

function handler(port) {
  const here = nodeOf(port);
  return async (req, res) => {
    const send = (data, code = 200) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify({ data })); };
    const url = new URL(req.url, 'http://x');
    const p = url.pathname.replace(/^\/api2\/json/, '');
    const body = ['POST', 'PUT'].includes(req.method) ? await readBody(req) : {};
    let m;

    if (p === '/access/ticket') return send({ ticket: 'PVE:demo@pve:DEMO', CSRFPreventionToken: 'demo', username: 'demo@pve' });
    if (p === '/version') return send({ version: '8.3.2', release: '8.3', repoid: 'demo' });
    if (p === '/cluster/nextid') { let id = 300; while (vms[id]) id++; return send(String(id)); }
    if (p === '/cluster/status' || p === '/cluster/resources') return send([]);
    if (p === '/nodes') return send([{ node: here, status: 'online', maxmem: 128 * GiB, mem: 41 * GiB, maxcpu: 32, cpu: 0.18, uptime: 864000 }]);

    if ((m = p.match(/^\/nodes\/([^/]+)\/status$/))) {
      return send({ uptime: 864000, cpu: 0.18, cpuinfo: { cpus: 32, model: 'AMD EPYC 7302P' }, memory: { total: 128 * GiB, used: 41 * GiB, free: 87 * GiB },
        rootfs: { total: 900 * GiB, used: 310 * GiB, avail: 590 * GiB }, pveversion: 'pve-manager/8.3.2' });
    }
    if ((m = p.match(/^\/nodes\/([^/]+)\/tasks\/([^/]+)\/status$/))) {
      return send({ upid: decodeURIComponent(m[2]), node: m[1], status: 'stopped', exitstatus: 'OK', type: 'demo' });
    }
    if ((m = p.match(/^\/nodes\/([^/]+)\/(lxc|storage|network)$/))) {
      if (m[2] === 'network') return send([{ iface: 'vmbr0', type: 'bridge', active: 1 }, { iface: 'vmbr1', type: 'bridge', active: 1, 'bridge_vlan_aware': 1 }]);
      if (m[2] === 'storage') return send([{ storage: 'local-lvm', type: 'lvmthin', total: 900 * GiB, used: 310 * GiB, avail: 590 * GiB, active: 1 }]);
      return send([]);
    }
    if ((m = p.match(/^\/nodes\/([^/]+)\/qemu$/))) {
      return send(Object.values(vms).filter((v) => v.node === m[1]).map(vmSummary));
    }
    if ((m = p.match(/^\/nodes\/([^/]+)\/qemu\/(\d+)(\/.*)?$/))) {
      const v = vms[m[2]];
      const rest = m[3] || '';
      if (!v || v.node !== m[1]) return send(null, 500);
      if (rest === '/status/current') return send(vmSummary(v));
      if (rest === '/config' && req.method === 'GET') return send(vmConfig(v));
      if (rest === '/config') { // POST/PUT: update tags, NICs, IP config
        for (const [k, val] of Object.entries(body)) {
          if (/^net\d+$/.test(k)) v.nets[k] = String(val);
          else if (k === 'tags') v.tags = String(val);
          else if (k === 'ipconfig0') v.ip = String(val);
          else if (k === 'name') v.name = String(val);
          else if (k === 'memory') v.memory = Number(val);
          else if (k === 'cores') v.cores = Number(val);
          else if (k === 'delete') String(val).split(',').forEach((d) => delete v.nets[d.trim()]);
        }
        return send(upid(v.node, 'qmconfig', v.vmid));
      }
      if ((m = rest.match(/^\/status\/(start|stop|shutdown|reboot|reset)$/))) {
        v.status = m[1] === 'start' || m[1] === 'reboot' || m[1] === 'reset' ? 'running' : 'stopped';
        if (v.status === 'running') v.started = Date.now();
        return send(upid(v.node, 'qm' + m[1], v.vmid));
      }
      if (rest === '/clone') {
        const id = Number(body.newid);
        const target = body.target || v.node;
        add(target, id, body.name || `${v.name}-clone`, { memory: v.memory, cores: v.cores, nets: { ...v.nets } });
        return send(upid(v.node, 'qmclone', v.vmid));
      }
      if (rest === '' && req.method === 'DELETE') { delete vms[v.vmid]; return send(upid(v.node, 'qmdestroy', v.vmid)); }
      if (rest === '/template') { v.template = true; return send(null); }
      if (rest.startsWith('/agent')) return send(null, 500); // no guest agent in the demo
      if (rest === '/vncproxy' || rest === '/termproxy') return send(null, 500); // consoles unavailable
      return send(null);
    }
    return req.method === 'GET' ? send([]) : send(null);
  };
}

for (const port of [8006, 8007]) {
  http.createServer(handler(port)).listen(port, () => console.log(`fake Proxmox ${nodeOf(port)} on :${port}`));
}
