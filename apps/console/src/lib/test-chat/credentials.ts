import { createApiKey, revokeApiKey } from '@/lib/apikeys/service';

export const testChatCredentialName = 'Chat di test (chiave temporanea 1h)';
export const testChatCredentialExpiration = '1h';

export type TestChatCredentialMetadata = {
  keyId: string;
  projectId: string;
  expiresAt: string | null;
};

export type IssueTestChatCredentialArgs = {
  projectId: string;
  onToken: (token: string) => void;
};

export type RevokeTestChatCredentialArgs = {
  projectId: string;
  keyId: string;
};

export type TestChatCredentialProvider = {
  issue: (args: IssueTestChatCredentialArgs) => Promise<TestChatCredentialMetadata>;
  revoke: (args: RevokeTestChatCredentialArgs) => Promise<void>;
};

export const apiKeyCredentialProvider: TestChatCredentialProvider = {
  async issue({ projectId, onToken }) {
    const created = await createApiKey({
      projectId,
      body: { name: testChatCredentialName, expires_at: testChatCredentialExpiration },
      onToken,
    });
    return {
      keyId: created.id,
      projectId: created.project_id,
      expiresAt: created.expires_at,
    };
  },
  async revoke({ projectId, keyId }) {
    await revokeApiKey({ projectId, keyId });
  },
};
