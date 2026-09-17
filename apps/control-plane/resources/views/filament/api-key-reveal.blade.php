<div
    x-data="{
        token: null,
        open: false,
        copy() {
            navigator.clipboard.writeText(this.token)
        },
        close() {
            this.open = false
            this.token = null
        },
    }"
    x-on:api-key-created.window="token = $event.detail.token; open = true"
    x-cloak
>
    <div
        x-show="open"
        x-cloak
        class="fixed inset-0 z-50 flex items-center justify-center bg-gray-950/50 p-4"
    >
        <div class="w-full max-w-lg rounded-xl bg-white p-6 shadow-xl dark:bg-gray-900">
            <h2 class="text-base font-semibold text-gray-950 dark:text-white">
                Copy your api key now
            </h2>

            <p class="mt-2 text-sm text-danger-600 dark:text-danger-400">
                This token is shown only once and cannot be retrieved again.
            </p>

            <code
                class="mt-4 block break-all rounded-lg bg-gray-100 p-3 text-xs text-gray-950 dark:bg-gray-800 dark:text-gray-100"
                x-text="token"
            ></code>

            <div class="mt-4 flex justify-end gap-2">
                <button
                    type="button"
                    class="fi-btn fi-btn-size-md fi-btn-color-primary"
                    x-on:click="copy()"
                >
                    Copy token
                </button>

                <button
                    type="button"
                    class="fi-btn fi-btn-size-md fi-btn-color-gray"
                    x-on:click="close()"
                >
                    I copied it
                </button>
            </div>
        </div>
    </div>
</div>
