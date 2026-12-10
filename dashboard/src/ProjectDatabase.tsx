import { useCallback, useEffect, useState } from 'react';
import { apiFetch } from './api';

interface Props {
  projectId: string;
  onCreated: () => Promise<void>;
}

type Status = 'none' | 'installing' | 'ready';

// One MariaDB database per project. The first request installs MariaDB when
// it is missing (202); the card keeps polling and finishes on its own.
export default function ProjectDatabase({ projectId, onCreated }: Props) {
  const [status, setStatus] = useState<Status | null>(null);
  const [database, setDatabase] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      const res = await apiFetch<{ status: Status; database: string }>(`/api/v1/projects/${projectId}/database`);
      setStatus(res.status);
      setDatabase(res.database);
    } catch (err) {
      setError((err as Error).message);
    }
  }, [projectId]);

  useEffect(() => { void load(); }, [load]);

  const create = useCallback(async () => {
    setBusy(true);
    setError('');
    try {
      const res = await apiFetch<{ status: Status; database?: string }>(`/api/v1/projects/${projectId}/database`, { method: 'POST' });
      setStatus(res.status);
      if (res.status === 'ready') {
        if (res.database) setDatabase(res.database);
        await onCreated();
      }
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }, [projectId, onCreated]);

  // While MariaDB installs, retry the request until the database exists.
  useEffect(() => {
    if (status !== 'installing') return;
    const id = window.setInterval(() => { void create(); }, 5000);
    return () => window.clearInterval(id);
  }, [status, create]);

  if (status === null) return null;
  return (
    <div className="card">
      <h3>Database MariaDB</h3>
      {error && <p style={{ color: 'var(--danger)' }}>{error}</p>}
      {status === 'ready' ? (
        <p>
          Database <code>{database}</code> aktif. Variabel <code>DB_*</code> sudah diisi di bawah; deploy ulang agar aplikasi
          memakainya.
        </p>
      ) : status === 'installing' ? (
        <p className="muted">MariaDB sedang dipasang di server. Database dibuat otomatis setelah selesai…</p>
      ) : (
        <>
          <p className="muted">
            Buat database dan user khusus project ini di MariaDB server ini (MariaDB dipasang otomatis bila belum ada). Kredensial
            disimpan terenkripsi sebagai <code>DB_HOST</code>, <code>DB_DATABASE</code>, <code>DB_USERNAME</code>,
            <code> DB_PASSWORD</code>. Untuk database luar, isi variabel itu sendiri.
          </p>
          <button className="primary" disabled={busy} onClick={() => void create()}>
            {busy ? 'Memproses…' : 'Buat database'}
          </button>
        </>
      )}
    </div>
  );
}
