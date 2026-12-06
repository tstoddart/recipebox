/* The Recipe Box — Core Alpine.js App Shell */

// Optional bearer-token auth interceptor (no-op unless api_token is stored in localStorage)
(function () {
    const origFetch = window.fetch.bind(window);
    window.fetch = function (input, init) {
        const token = localStorage.getItem('api_token') || '';
        const url = typeof input === 'string' ? input : (input && input.url) || '';
        if (token && url.startsWith('/api/')) {
            const nextInit = Object.assign({}, init);
            const headers = new Headers(nextInit.headers || (typeof input !== 'string' && input ? input.headers : undefined));
            if (!headers.has('Authorization')) {
                headers.set('Authorization', `Bearer ${token}`);
            }
            nextInit.headers = headers;
            return origFetch(input, nextInit);
        }
        return origFetch(input, init);
    };
})();

function mergeMixins(base, ...mixins) {
    for (const m of mixins) {
        if (!m) continue;
        Object.defineProperties(base, Object.getOwnPropertyDescriptors(m));
    }
    return base;
}

document.addEventListener('alpine:init', () => {
    Alpine.data('mealApp', () => mergeMixins({
        currentTab: 'recipes',
        sseConnected: false,
        eventSource: null,

        // Theme State & Dynamic Status Bar (warm linen light mode by default)
        theme: localStorage.getItem('chef_theme') || 'light',

        initTheme() {
            if (this.theme === 'dark') {
                document.documentElement.classList.add('dark');
            } else {
                document.documentElement.classList.remove('dark');
            }
            this.updateThemeMeta();
        },

        toggleTheme() {
            this.theme = this.theme === 'dark' ? 'light' : 'dark';
            try {
                localStorage.setItem('chef_theme', this.theme);
            } catch (e) {}
            if (this.theme === 'dark') {
                document.documentElement.classList.add('dark');
            } else {
                document.documentElement.classList.remove('dark');
            }
            this.updateThemeMeta();
            this.showToast(this.theme === 'dark' ? 'Dark mode enabled' : 'Light mode enabled');
        },

        updateThemeMeta() {
            const isDark = this.theme === 'dark';
            const themeColor = isDark ? '#161412' : '#FAF7F2';
            const statusBarMeta = document.querySelector('meta[name="apple-mobile-web-app-status-bar-style"]');
            const themeColorMeta = document.querySelector('meta[name="theme-color"]');
            if (themeColorMeta) themeColorMeta.setAttribute('content', themeColor);
            if (statusBarMeta) statusBarMeta.setAttribute('content', 'black-translucent');
            document.documentElement.style.backgroundColor = themeColor;
            if (document.body) document.body.style.backgroundColor = themeColor;
        },

        // Notifications / Toast
        toastMessage: '',
        toastTimeout: null,
        showToast(msg) {
            this.toastMessage = msg;
            if (this.toastTimeout) clearTimeout(this.toastTimeout);
            this.toastTimeout = setTimeout(() => { this.toastMessage = ''; }, 3500);
        },

        // Recipes State
        recipes: [],
        categories: [],
        availableTags: [],
        searchQuery: '',
        selectedCategory: '',
        selectedTag: '',
        favoritesOnly: false,
        sortBy: 'recent', // 'recent', 'name', 'time', 'fav'
        isLoadingRecipes: false,
        selectedRecipe: null,
        newTagInput: '',
        tagAutocompleteOpen: false,
        tagAutocompleteIndex: -1,
        recipeModalOpen: false,
        cookMode: false,
        cookStepIndex: 0,
        cookIngredientsOpen: false,
        showTagManager: false,
        allTagsModalOpen: false,
        recipeScale: 1.0,
        recipeServings: 4,
        recipeBaseYield: 4,
        preppedIngredients: {},
        completedSteps: {},
        activeTimers: {}, // timerId -> { secondsLeft, totalSeconds, intervalId, label }
        wakeLockSentinel: null,

        // Planner State
        weekOffset: 0, // 0 = current week, -1 = last week, 1 = next week
        weekDays: [],
        planEntries: [],
        isLoadingPlan: false,
        planModalOpen: false,
        planTargetDate: '',
        planTargetSlot: 'dinner',
        planSearchQuery: '',
        planCustomTitle: '',
        planServings: 2,

        // Grocery State
        groceryItems: [],
        newGroceryName: '',
        newGroceryAisle: 'Produce',
        showPantryStaples: false,
        groceryMenuOpen: false,
        isLoadingGroceries: false,

        // Optional External Shopper Sidecar State (hidden unless SHOPPER_URL is configured)
        shopperUrl: localStorage.getItem('shopper_api_url') || '',
        shopperModalOpen: false,
        shopperShowSettings: false,
        shopperJob: null,
        shopperOrderContext: null,
        shopperAwaitingChoice: false,
        shopperLoadingContext: false,
        shopperTargetChoice: 'amendable',
        shopperPendingItems: [],
        shopperCandidateQtyOverrides: {},
        dismissedAmendOrderId: localStorage.getItem('shopper_dismissed_amend_order_id') || '',
        isSendingToShopper: false,
        isSyncingShopperHistory: false,
        isPlacingWaitroseOrder: false,
        _shopperEventSource: null,
        _shopperPollTimer: null,
        _shopperCheckedIds: new Set(),

        // Chat / Kitchen Assistant State
        chatMessages: [
            {
                role: 'model',
                content: 'Hello! What are we cooking? Ask for dinner ideas from The Recipe Box, ingredient swaps, or a weekly meal plan.'
            }
        ],
        chatInput: '',
        isChatLoading: false,
        chatAtBottom: true,
        chatAbortController: null,
        editingChatIndex: null,
        editingChatText: '',
        isGeneratingGroceries: false,
        isAiOptimizingGroceries: false,

        // Import Modal & Photo Scan
        importModalOpen: false,
        importTab: 'photo', // 'photo' or 'url'
        importUrl: '',
        isImporting: false,
        photoFile: null,
        photoPreviewUrl: null,
        generateHeroImage: true,
        aiCapabilities: { provider: 'gemini', model: '', chat: true, vision: true, image_gen: true },
        photoImportStatus: '',
        isGeneratingHero: false,
        imageBuster: 0,

        // Initialization
        init() {
            this.initTheme();
            this.initChat();
            this.calculateWeekDays();
            this.fetchRecipes();
            this.fetchCategories();
            this.fetchTags();
            this.fetchPlan();
            this.fetchGroceries();
            this.fetchCapabilities();
            this.initSSE();
            this.handleShareTarget();
            this.handleInitialRouting();

            // Keep browser Back/Forward in sync with recipe modal & tabs
            window.addEventListener('popstate', () => {
                this.syncFromUrl();
            });

            // Auto-scroll chat to latest message & keep URL in sync when switching tabs
            this.$watch('currentTab', (tab) => {
                if (tab === 'chat') {
                    this.scrollChatToBottom(false);
                }
                if (!this.recipeModalOpen) {
                    this.syncTabUrl(tab, true);
                }
            });
            if (this.currentTab === 'chat') {
                this.scrollChatToBottom(false);
            }

            // Handle tab/PWA visibility change
            document.addEventListener('visibilitychange', async () => {
                if (document.visibilityState === 'visible') {
                    if (this.cookMode) {
                        await this.requestWakeLock();
                    }
                    this.fetchGroceries(true);
                    this.fetchPlan(true);
                }
            });
        },

        async fetchCapabilities() {
            try {
                const res = await fetch('/api/capabilities');
                if (res.ok) {
                    const caps = await res.json();
                    this.aiCapabilities = { ...this.aiCapabilities, ...caps };
                    if (!this.aiCapabilities.image_gen) {
                        this.generateHeroImage = false;
                    }
                    if (!this.shopperUrl && caps.shopper_url) {
                        this.shopperUrl = caps.shopper_url;
                    }
                }
            } catch (e) {}
        },

        // Web Share Target URL handler
        handleShareTarget() {
            const urlParams = new URLSearchParams(window.location.search);
            const sharedUrl = urlParams.get('import_url') || urlParams.get('url') || urlParams.get('text');
            if (sharedUrl && sharedUrl.startsWith('http')) {
                this.importUrl = sharedUrl;
                this.importModalOpen = true;
                // Clean URL params without reloading
                window.history.replaceState({}, document.title, window.location.pathname);
            }
        },

        // Deep linking / SPA routing on initial load & browser history navigation
        getTabPath(tab) {
            if (tab === 'planner') return '/planner';
            if (tab === 'groceries') return '/groceries';
            if (tab === 'chat') return '/chat';
            return '/';
        },

        syncTabUrl(tab, replace = true) {
            const targetPath = this.getTabPath(tab);
            if (window.location.pathname !== targetPath) {
                if (replace) {
                    window.history.replaceState({ tab }, '', targetPath);
                } else {
                    window.history.pushState({ tab }, '', targetPath);
                }
            }
            document.title = 'The Recipe Box';
        },

        syncFromUrl() {
            const path = window.location.pathname;
            const recipeMatch = path.match(/^\/recipes\/([^/?#]+)/);
            if (recipeMatch) {
                const recipeId = decodeURIComponent(recipeMatch[1]);
                if (!this.recipeModalOpen || this.selectedRecipe?.id !== recipeId) {
                    this.openRecipeById(recipeId, null, false);
                }
                return;
            }
            if (this.recipeModalOpen) {
                this.closeRecipe(false);
            }
            if (path.startsWith('/planner')) {
                this.currentTab = 'planner';
                const urlParams = new URLSearchParams(window.location.search);
                const dateParam = urlParams.get('date');
                if (dateParam && /^\d{4}-\d{2}-\d{2}$/.test(dateParam)) {
                    this.weekStart = this.getMonday(new Date(dateParam + 'T12:00:00'));
                    this.fetchPlan();
                }
            } else if (path.startsWith('/groceries')) {
                this.currentTab = 'groceries';
            } else if (path.startsWith('/chat')) {
                this.currentTab = 'chat';
            } else {
                this.currentTab = 'recipes';
            }
            document.title = 'The Recipe Box';
        },

        handleInitialRouting() {
            this.syncFromUrl();
        },

        // --- Server-Sent Events (Live Sync) ---
        initSSE() {
            if (this.eventSource) this.eventSource.close();

            const apiToken = localStorage.getItem('api_token') || '';
            const eventsUrl = apiToken ? `/api/events?token=${encodeURIComponent(apiToken)}` : '/api/events';
            this.eventSource = new EventSource(eventsUrl);

            this.eventSource.addEventListener('connected', () => {
                this.sseConnected = true;
            });

            this.eventSource.addEventListener('ping', () => {
                this.sseConnected = true;
            });

            this.eventSource.addEventListener('grocery_updated', (e) => {
                try {
                    const raw = JSON.parse(e.data || '{}');
                    const data = (raw && raw.data !== undefined) ? raw.data : raw;
                    if (data.optimizing !== undefined) {
                        this.isAiOptimizingGroceries = Boolean(data.optimizing);
                        if (!this.isAiOptimizingGroceries && this._rationalizeTimeout) {
                            clearTimeout(this._rationalizeTimeout);
                            this._rationalizeTimeout = null;
                        }
                        if (data.action === 'rationalize') {
                            this.showToast(`✨ Merged & consolidated into ${data.total} clean items!`);
                        } else if (data.action === 'rationalize_failed') {
                            this.showToast('⚠️ Could not merge grocery list (AI timeout or error)');
                        }
                    }
                } catch (err) {}
                this.fetchGroceries(true);
            });

            this.eventSource.addEventListener('plan_updated', (e) => {
                this.fetchPlan(true);
            });

            this.eventSource.addEventListener('recipe_updated', (e) => {
                this.fetchRecipes(true);
                this.fetchCategories();
                this.fetchTags();
            });

            this.eventSource.onerror = () => {
                this.sseConnected = false;
            };
        },

    },
        window.RecipeBoxRecipes,
        window.RecipeBoxPlanner,
        window.RecipeBoxGroceries,
        window.RecipeBoxChat
    ));
});
