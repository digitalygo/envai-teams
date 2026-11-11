<?php

declare(strict_types=1);

namespace App\Notifications;

use App\Enums\CompanyRole;
use DateTimeInterface;
use Illuminate\Notifications\Messages\MailMessage;
use Illuminate\Notifications\Notification;

final class CompanyInvitationNotification extends Notification
{
    public function __construct(
        private readonly string $token,
        private readonly string $companyName,
        private readonly CompanyRole $role,
        private readonly DateTimeInterface $expiresAt,
    ) {}

    public function via(object $notifiable): array
    {
        return ['mail'];
    }

    public function toMail(object $notifiable): MailMessage
    {
        $url = rtrim((string) config('envai.invitations.landing_url'), '#').'#token='.rawurlencode($this->token);

        return (new MailMessage)
            ->subject('You have been invited to '.$this->companyName)
            ->line('You have been invited to join '.$this->companyName.' with the '.$this->role->value.' role.')
            ->action('Accept invitation', $url)
            ->line('This invitation expires on '.$this->expiresAt->format('Y-m-d H:i:s').' UTC.');
    }
}
