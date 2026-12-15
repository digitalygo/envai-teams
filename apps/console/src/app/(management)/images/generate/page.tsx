'use client';

import { Suspense } from 'react';
import { useManagementUser } from '@/components/shell/management-user';
import { ImageGenerateView } from '@/components/images/image-generate-view';

export default function ImageGeneratePage() {
  const user = useManagementUser();
  return (
    <Suspense fallback={null}>
      <ImageGenerateView sessionIdentity={user.id} />
    </Suspense>
  );
}
