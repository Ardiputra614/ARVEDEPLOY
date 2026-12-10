import { useState } from 'react';
import { apiFetch, GitHubAppStatus, GitHubConnection } from './api';

interface Props {
  app: GitHubAppStatus | null;
  legacy: GitHubConnection | null;
  onChanged: () => Promise<void>;
  confirm: (title: string, action: () => Promise<void>) => void;
}

export async function startAppInstall() {
  const res = await apiFetch<{ url: string }>('/api/v1/github/app/install', { method: 'POST' });
  window.location.href = res.url;
}

export default function GitHubSettings({ app, legacy, onChanged, confirm }: Props) {
  const [token, setToken] = useState('');
  const [error, setError] = useState('');

  async function run(fn: () => Promise<unknown>) {
    setError('');
    try {
      await fn();
      await onChanged();
    } catch (err) {
      setError((err as Error).message);
    }
  }

  if (app?.configured) {
    return (
      <div className="card">
        <h3>GitHub App{app.slug ? ` (${app.slug})` : ''}</h3>
        {error && <p style={{ color: 'var(--danger)' }}>{error}</p>}
        <p className="muted">
          Akses repository memakai token instalasi GitHub App yang berumur pendek. Setiap push ke branch project
          memicu deploy otomatis.
        </p>
        {app.installations.length === 0 ? (
          <p>Belum ada akun atau organisasi yang terhubung.</p>
        ) : (
          <table>
            <thead><tr><th>Akun</th><th>Tipe</th><th>ID instalasi</th><th /></tr></thead>
            <tbody>
              {app.installations.map((inst) => (
                <tr key={inst.id}>
                  <td>{inst.account_login}</td>
                  <td>{inst.account_type}</td>
                  <td><code>{inst.id}</code></td>
                  <td>
                    <button className="danger" onClick={() => confirm(
                      `Putuskan ${inst.account_login} dari ARVEDEPLOY? Project dari akun ini tidak bisa build sampai dihubungkan lagi.`,
                      () => run(() => apiFetch(`/api/v1/github/app/installations/${inst.id}`, { method: 'DELETE' })),
                    )}>Putuskan</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <div className="row" style={{ marginTop: 12 }}>
          <button className="primary" onClick={() => void run(startAppInstall)}>Hubungkan akun/organisasi GitHub</button>
          <button className="nav-btn bordered" onClick={() => void run(() => apiFetch('/api/v1/github/app/sync', { method: 'POST' }))}>
            Sinkronkan instalasi yang sudah ada
          </button>
        </div>
      </div>
    );
  }

  if (legacy === null) return null;

  return (
    <div className="card">
      <h3>GitHub (token manual)</h3>
      {error && <p style={{ color: 'var(--danger)' }}>{error}</p>}
      <p className="muted">
        GitHub App belum dikonfigurasi di server. Lihat <code>docs/GITHUB_APP.md</code> untuk login dengan GitHub dan
        auto deploy tanpa token manual.
      </p>
      {legacy.connected ? (
        <>
          <p>Terhubung sebagai <strong>{legacy.account}</strong>. Token disimpan terenkripsi dan tidak pernah ditampilkan lagi.</p>
          <button className="danger" onClick={() => confirm(
            'Putuskan GitHub? Build dari repository privat berhenti sampai token dihubungkan lagi.',
            () => run(() => apiFetch('/api/v1/github/connection', { method: 'DELETE' })),
          )}>Putuskan</button>
        </>
      ) : (
        <div className="row">
          <input type="password" placeholder="GitHub token" value={token} onChange={(e) => setToken(e.target.value)} />
          <button className="primary" onClick={() => void run(async () => {
            if (!token) return;
            await apiFetch('/api/v1/github/connection', { method: 'POST', body: JSON.stringify({ token }) });
            setToken('');
          })}>Hubungkan</button>
        </div>
      )}
    </div>
  );
}
