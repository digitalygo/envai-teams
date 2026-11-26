<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <meta name="color-scheme" content="light">
    <meta name="supported-color-schemes" content="light">
    <title>Verify your email for Envai Teams</title>
</head>
<body style="margin:0;padding:0;background-color:#f4f4f5;color:#18181b;font-family:ui-sans-serif,system-ui,-apple-system,'Segoe UI',Roboto,'Helvetica Neue',Arial,sans-serif;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;">Verify your email address to start using Envai Teams.</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:#f4f4f5;">
    <tr>
        <td align="center" style="padding:32px 16px;">
            <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;max-width:560px;background-color:#ffffff;border:1px solid #e4e4e7;border-radius:16px;border-top:4px solid #f5833f;">
                <tr>
                    <td style="padding:32px 32px 0 32px;">
                        <table role="presentation" cellpadding="0" cellspacing="0" border="0">
                            <tr>
                                <td aria-hidden="true" align="center" valign="middle" bgcolor="#f5833f" style="width:36px;height:36px;background-color:#f5833f;border-radius:8px;color:#09090b;font-size:16px;font-weight:600;line-height:36px;text-align:center;">E</td>
                                <td style="padding-left:12px;color:#18181b;font-size:16px;font-weight:600;">Envai Teams</td>
                            </tr>
                        </table>
                    </td>
                </tr>
                <tr>
                    <td style="padding:28px 32px 0 32px;">
                        <h1 style="margin:0;color:#18181b;font-size:28px;font-weight:600;line-height:1.25;">Welcome to Envai Teams</h1>
                        <p style="margin:16px 0 0 0;color:#3f3f46;font-size:16px;line-height:1.6;">Thanks for signing up. Verify your email address to start using teams.</p>
                    </td>
                </tr>
                <tr>
                    <td style="padding:28px 32px 0 32px;">
                        <table role="presentation" cellpadding="0" cellspacing="0" border="0">
                            <tr>
                                <td bgcolor="#f5833f" style="background-color:#f5833f;border-radius:8px;">
                                    <a href="{{ $verificationUrl }}" style="display:inline-block;padding:14px 22px;color:#09090b;font-size:16px;font-weight:600;line-height:1.2;text-decoration:none;">Verify email address</a>
                                </td>
                            </tr>
                        </table>
                        <p style="margin:16px 0 0 0;color:#52525b;font-size:14px;line-height:1.6;">This link expires in 60 minutes.</p>
                    </td>
                </tr>
                <tr>
                    <td style="padding:28px 32px 0 32px;">
                        <p style="margin:0;color:#3f3f46;font-size:15px;line-height:1.6;">If you did not create an Envai Teams account, you can ignore this email.</p>
                    </td>
                </tr>
                <tr>
                    <td style="padding:28px 32px 32px 32px;">
                        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="border-top:1px solid #e4e4e7;">
                            <tr>
                                <td style="padding-top:20px;">
                                    <p style="margin:0;color:#52525b;font-size:13px;line-height:1.6;">If the button does not work, copy and paste this link into your browser:</p>
                                    <p style="margin:8px 0 0 0;color:#18181b;font-size:13px;line-height:1.6;word-break:break-all;"><a href="{{ $verificationUrl }}" style="color:#9f3e12;text-decoration:underline;">{{ $verificationUrl }}</a></p>
                                </td>
                            </tr>
                        </table>
                    </td>
                </tr>
            </table>
        </td>
    </tr>
</table>
</body>
</html>
