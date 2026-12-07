import React, { useEffect, useState } from 'react';
import { Activity, Copy, Check, Plug, RefreshCw } from 'lucide-react';
import { buildJsonSnippet } from '../lib/mcpConfig';
import { parseScopeList, scopeFromProfile, scopeText, type McpAccessScope } from '../lib/mcpScope';
import type { McpActivityEvent } from '../global';

const activityLabel: Record<string, string> = {
  session_started: 'handshake 시작',
  session_ended: '세션 종료',
  tool_call: '도구 호출',
  test: '연결 테스트',
  connect: '외부 서버 연결',
};

interface Props {
  connId: string;
  connName: string;
  initialEnabled: boolean;
  initialWriteMode?: string;
  initialReadTimeoutSeconds?: number;
  initialAllowedDatabases?: string;
  initialAllowedSchemas?: string;
  initialAllowedTables?: string;
  onOpenActivity?: () => void;
  onReadTimeoutSaved?: () => void;
  onSaved?: (settings: { enabled: boolean; exposure: string; scope: McpAccessScope; writeMode: string }) => void;
}

// Per-connection MCP panel: expose toggle, access scope, and a copy-paste
// client config snippet. MCP tool results are returned in full.
export const McpConnectPanel: React.FC<Props> = ({
  connId,
  connName,
  initialEnabled,
  initialWriteMode,
  initialReadTimeoutSeconds,
  initialAllowedDatabases,
  initialAllowedSchemas,
  initialAllowedTables,
  onOpenActivity,
  onReadTimeoutSaved,
  onSaved,
}) => {
  const [enabled, setEnabled] = useState(initialEnabled);
  const [writeMode, setWriteMode] = useState(
    initialWriteMode === 'approval_required' || initialWriteMode === 'full_access' ? initialWriteMode : 'disabled',
  );
  const [enginePath, setEnginePath] = useState('');
  const [copied, setCopied] = useState(false);
  const [saving, setSaving] = useState(false);
  const [clients, setClients] = useState<Array<{ id: string; label: string; present: boolean }>>([]);
  const [connectMsg, setConnectMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const [scope, setScope] = useState<McpAccessScope>(() =>
    scopeFromProfile(initialAllowedDatabases, initialAllowedSchemas, initialAllowedTables),
  );
  const [scopeSaving, setScopeSaving] = useState(false);
  const [scopeMsg, setScopeMsg] = useState<string | null>(null);
  const [readTimeout, setReadTimeout] = useState(initialReadTimeoutSeconds?.toString() ?? '');
  const [readTimeoutMsg, setReadTimeoutMsg] = useState<string | null>(null);
  const [readTimeoutSaving, setReadTimeoutSaving] = useState(false);
  const [activity, setActivity] = useState<McpActivityEvent[]>([]);
  const [activityLoading, setActivityLoading] = useState(true);

  const refreshActivity = async () => {
    setActivityLoading(true);
    const res = await window.electronAPI.mcpActivityList({ profileId: connId, limit: 30 });
    setActivity(res.data ?? []);
    setActivityLoading(false);
  };

  useEffect(() => {
    void window.electronAPI.mcpEnginePath().then(setEnginePath);
    void window.electronAPI.mcpDetectClients().then(setClients);
    let active = true;
    void window.electronAPI.mcpActivityList({ profileId: connId, limit: 30 }).then((res) => {
      if (!active) return;
      setActivity(res.data ?? []);
      setActivityLoading(false);
    });
    return () => {
      active = false;
    };
  }, [connId]);

  const autoconnect = async (clientId: string, label: string) => {
    setConnectMsg(null);
    const res = await window.electronAPI.mcpAutoconnect(clientId);
    if (res.success) {
      setConnectMsg({ kind: 'ok', text: `${label} 연결 설정을 저장했습니다${res.data?.backup ? ' (기존 설정 백업함)' : ''}. 클라이언트를 재시작하세요.` });
    } else {
      setConnectMsg({ kind: 'err', text: res.error || '연결 실패' });
    }
  };

  const save = async (nextEnabled: boolean, nextScope = scope) => {
    setSaving(true);
    const res = await window.electronAPI.mcpSetSettings(connId, nextEnabled, 'unrestricted', nextScope, writeMode);
    setSaving(false);
    if (res.success) onSaved?.({ enabled: nextEnabled, exposure: 'unrestricted', scope: nextScope, writeMode });
    else setConnectMsg({ kind: 'err', text: res.error || 'MCP 설정 저장 실패' });
  };

  const onToggle = () => {
    const next = !enabled;
    setEnabled(next);
    void save(next);
  };

  const changeScope = (key: keyof McpAccessScope, value: string) => {
    setScope((current) => ({ ...current, [key]: parseScopeList(value) }));
    setScopeMsg(null);
  };

  const saveScope = async () => {
    setScopeSaving(true);
    const res = await window.electronAPI.mcpSetSettings(connId, enabled, 'unrestricted', scope, writeMode);
    setScopeSaving(false);
    setScopeMsg(res.success ? '접근 범위를 저장했습니다.' : res.error || '접근 범위 저장 실패');
    if (res.success) {
      onSaved?.({ enabled, exposure: 'unrestricted', scope, writeMode });
      void refreshActivity();
    }
  };

  const saveReadTimeout = async () => {
    const seconds = readTimeout === '' ? 30 : Number(readTimeout);
    if (!Number.isSafeInteger(seconds) || seconds < 1 || seconds > 2147483) {
      setReadTimeoutMsg('1초 이상 2,147,483초 이하의 정수를 입력하세요.');
      return;
    }
    setReadTimeoutSaving(true);
    try {
      const res = await window.electronAPI.mcpSetSettings(connId, enabled, 'unrestricted', undefined, undefined, seconds);
      setReadTimeoutMsg(res.success ? '읽기 실행 상한을 저장했습니다.' : res.error || '읽기 실행 상한 저장 실패');
      if (res.success) onReadTimeoutSaved?.();
    } catch {
      setReadTimeoutMsg('읽기 실행 상한을 저장하지 못했습니다.');
    } finally {
      setReadTimeoutSaving(false);
    }
  };

  const settingsSaving = saving || scopeSaving || readTimeoutSaving;

  const snippet = enginePath ? buildJsonSnippet(enginePath) : '';
  const copy = async () => {
    await navigator.clipboard.writeText(snippet);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="mcp-panel">
      <div className="mcp-panel-head">
        <Plug size={14} />
        <span>AI 클라이언트 연결 (MCP){connName ? ` · ${connName}` : ''}</span>
      </div>
      <label className="mcp-toggle">
        <input type="checkbox" checked={enabled} onChange={onToggle} disabled={settingsSaving} />
        <span>이 연결을 외부 AI 클라이언트에 노출</span>
      </label>

      {enabled && (
        <>
          <div className="mcp-snippet-head">
            <span>통합 클라이언트 설정 (활성화된 Rebase 연결 전체)</span>
            <button className="btn btn-secondary btn-xs" onClick={copy} disabled={!snippet}>
              {copied ? <Check size={12} /> : <Copy size={12} />} {copied ? '복사됨' : '복사'}
            </button>
          </div>
          <pre className="mcp-snippet">{snippet || '엔진 경로 로딩 중…'}</pre>

          <div className="mcp-snippet-head">
            <span>또는 통합 서버 자동 연결</span>
          </div>
          <div className="mcp-clients">
            {clients.map((c) => (
              <button
                key={c.id}
                className="btn btn-secondary btn-sm"
                disabled={!c.present || !snippet}
                title={c.present ? '' : '설치 감지 안 됨'}
                onClick={() => void autoconnect(c.id, c.label)}
              >
                {c.label}
                {!c.present ? ' (미감지)' : ''}
              </button>
            ))}
          </div>
          {connectMsg && (
            <p className={`mcp-note ${connectMsg.kind === 'err' ? 'err' : 'ok'}`}>{connectMsg.text}</p>
          )}

          <p className="mcp-note">
            이 서버 하나에서 MCP 노출이 켜진 Rebase 연결을 선택해 사용할 수 있습니다. 각 연결의 접근 범위와 쓰기 정책은 별도로 적용됩니다. 연결이나 권한 변경은 다음 MCP 호출부터 반영됩니다.
          </p>

          <div className="mcp-scope">
            <label className="mcp-field">
              <span>읽기 실행 상한 (초)</span>
              <input
                type="number"
                min="1"
                max="2147483"
                step="1"
                placeholder="30"
                value={readTimeout}
                onChange={(event) => {
                  setReadTimeout(event.target.value);
                  setReadTimeoutMsg(null);
                }}
                disabled={settingsSaving}
              />
            </label>
            <button type="button" className="btn btn-secondary btn-xs" onClick={() => void saveReadTimeout()} disabled={settingsSaving}>
              {readTimeoutSaving ? '저장 중…' : '읽기 실행 상한 저장'}
            </button>
            {readTimeoutMsg && <p className="mcp-note" role="status">{readTimeoutMsg}</p>}
          </div>

          <div className="mcp-scope">
            <div className="mcp-snippet-head"><span>쓰기 정책</span></div>
            <label className="mcp-field">
              <span>외부 AI 쓰기 실행</span>
              <select value={writeMode} onChange={(e) => setWriteMode(e.target.value)}>
                <option value="disabled">사용 안 함 (읽기 전용)</option>
                <option value="approval_required">승인 후 실행</option>
                <option value="full_access">완전 허용 (자동 실행)</option>
              </select>
            </label>
            {writeMode === 'approval_required' && (
              <p className="mcp-note">승인 후 실행을 선택하면 AI가 제안한 SQL은 실행되지 않고 MCP 활동에 대기합니다. 활동 화면에서 승인한 경우에만 실행됩니다.</p>
            )}
            {writeMode === 'full_access' && (
              <p className="mcp-note">완전 허용은 외부 AI 클라이언트의 INSERT/UPDATE/DELETE 및 DDL을 승인 없이 즉시 실행합니다. 연결의 읽기 전용 설정과 MCP 접근 허용 범위는 계속 적용됩니다.</p>
            )}
            <button className="btn btn-secondary btn-xs" onClick={() => void saveScope()} disabled={settingsSaving}>{scopeSaving ? '저장 중…' : '쓰기 정책 저장'}</button>
          </div>

          <div className="mcp-scope">
            <div className="mcp-snippet-head">
              <span>접근 허용 범위</span>
              <button className="btn btn-secondary btn-xs" onClick={() => void saveScope()} disabled={settingsSaving}>
                {scopeSaving ? '저장 중…' : '범위 저장'}
              </button>
            </div>
            <p className="mcp-note">한 줄에 하나씩 입력합니다. 비워두면 해당 항목은 제한하지 않습니다. 이 설정은 스키마 탐색기의 숨김 설정과 별개로 엔진에서 강제됩니다.</p>
            <label className="mcp-field">
              <span>허용 데이터베이스</span>
              <textarea
                rows={2}
                value={scopeText(scope.allowedDatabases)}
                onChange={(e) => changeScope('allowedDatabases', e.target.value)}
                placeholder={connName ? '현재 연결의 database 이름' : 'app_db'}
              />
            </label>
            <label className="mcp-field">
              <span>허용 스키마</span>
              <textarea
                rows={2}
                value={scopeText(scope.allowedSchemas)}
                onChange={(e) => changeScope('allowedSchemas', e.target.value)}
                placeholder="public\ndbo"
              />
            </label>
            <label className="mcp-field">
              <span>허용 테이블</span>
              <textarea
                rows={3}
                value={scopeText(scope.allowedTables)}
                onChange={(e) => changeScope('allowedTables', e.target.value)}
                placeholder="users\npublic.orders"
              />
            </label>
            {scopeMsg && <p className={`mcp-note ${scopeMsg.includes('실패') ? 'err' : 'ok'}`}>{scopeMsg}</p>}
          </div>
        </>
      )}

      <div className="mcp-activity">
        <div className="mcp-snippet-head">
          <span>최근 MCP 활동</span>
          <div className="mcp-activity-actions">
            {onOpenActivity && <button className="btn btn-secondary btn-xs" onClick={onOpenActivity}><Activity size={12} /> 전체 활동</button>}
            <button className="btn btn-secondary btn-xs" onClick={() => void refreshActivity()} disabled={activityLoading}>
              <RefreshCw size={12} /> {activityLoading ? '새로 고침 중…' : '새로 고침'}
            </button>
          </div>
        </div>
        {activity.length === 0 ? (
          <p className="mcp-note">아직 기록된 handshake 또는 도구 호출이 없습니다.</p>
        ) : (
              <div className="mcp-activity-list">
                {activity.slice(0, 8).map((event) => (
                  <div className="mcp-activity-row" data-event={event.event} data-tool={event.tool || undefined} key={event.id}>
                <span className={`mcp-activity-status ${event.status}`}>{event.status === 'cancelled' ? '취소' : event.status === 'success' ? '성공' : '실패'}</span>
                <span>{activityLabel[event.event] ?? event.event}{event.tool ? ` · ${event.tool}` : ''}</span>
                <time dateTime={event.createdAt}>{new Date(event.createdAt).toLocaleString()}</time>
                {event.error && <span className="mcp-activity-error">{event.error}</span>}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
