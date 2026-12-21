'use client';

import { useTranslations } from 'next-intl';
import { Circle, CircleCheck, KeyRound, Mail, ShieldCheck } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { formatDate } from '@/lib/format-date';
import type { AuthUser } from '@/lib/auth/schemas';

type StatusCardProps = {
  icon: LucideIcon;
  title: string;
  badge: {
    label: string;
    variant: 'success' | 'neutral' | 'accent';
    icon: LucideIcon;
  };
  hint: string;
};

function StatusCard({ icon: Icon, title, badge, hint }: StatusCardProps) {
  const BadgeIcon = badge.icon;
  return (
    <Card className="h-full">
      <CardHeader>
        <div className="flex items-center gap-2.5">
          <Icon aria-hidden="true" className="size-5 text-ink-muted" />
          <CardTitle className="text-base">{title}</CardTitle>
        </div>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <div>
          <Badge variant={badge.variant}>
            <BadgeIcon aria-hidden="true" className="size-4" />
            {badge.label}
          </Badge>
        </div>
        <p className="text-sm leading-relaxed text-ink-muted">{hint}</p>
      </CardContent>
    </Card>
  );
}

type StatusCardsProps = {
  user: AuthUser;
  companyAdminName: string | null;
};

export function StatusCards({ user, companyAdminName }: StatusCardsProps) {
  const t = useTranslations('dashboard');
  const verifiedOn = user.email_verified ? formatDate(user.email_verified_at ?? '') : null;

  const adminKind = user.is_super_admin
    ? 'globalAdmin'
    : companyAdminName !== null
      ? 'companyAdmin'
      : null;
  return (
    <div
      className={
        adminKind !== null
          ? 'grid gap-4 sm:grid-cols-2 lg:grid-cols-3'
          : 'grid gap-4 sm:grid-cols-2'
      }
    >
      <StatusCard
        icon={Mail}
        title={t('status.emailVerification.title')}
        badge={{
          label: user.email_verified
            ? t('status.emailVerification.verified')
            : t('status.emailVerification.unverified'),
          variant: user.email_verified ? 'success' : 'neutral',
          icon: user.email_verified ? CircleCheck : Circle,
        }}
        hint={
          user.email_verified
            ? verifiedOn !== null
              ? t('status.emailVerification.verifiedOn', { date: verifiedOn })
              : t('status.emailVerification.verified')
            : t('status.emailVerification.unverifiedHint')
        }
      />
      <StatusCard
        icon={ShieldCheck}
        title={t('status.session.title')}
        badge={{ label: t('status.session.active'), variant: 'success', icon: CircleCheck }}
        hint={t('status.session.hint')}
      />
      {adminKind !== null && (
        <StatusCard
          icon={KeyRound}
          title={t(`status.${adminKind}.title`)}
          badge={{ label: t(`status.${adminKind}.active`), variant: 'accent', icon: CircleCheck }}
          hint={
            adminKind === 'globalAdmin'
              ? t('status.globalAdmin.hint')
              : t('status.companyAdmin.hint', { company: companyAdminName ?? '' })
          }
        />
      )}
    </div>
  );
}
