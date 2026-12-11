'use client';

import { CompanySettingsView } from '@/components/settings/company-settings/company-settings-view';
import { useManagementUser } from '@/components/shell/management-user';

export default function CompanySettingsPage() {
  const user = useManagementUser();
  return <CompanySettingsView user={user} />;
}
