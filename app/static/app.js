/* Meal Planner & Recipe Assistant Alpine.js App */

document.addEventListener('alpine:init', () => {
    Alpine.data('mealApp', () => ({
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

            this.eventSource = new EventSource('/api/events');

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

        // --- Recipe Management ---
        async fetchRecipes(silent = false) {
            if (!silent) this.isLoadingRecipes = true;
            try {
                const params = new URLSearchParams();
                if (this.searchQuery.trim()) params.append('q', this.searchQuery.trim());
                if (this.selectedCategory) params.append('category', this.selectedCategory);
                if (this.selectedTag) params.append('tag', this.selectedTag);
                if (this.favoritesOnly) params.append('favorite', 'true');

                const res = await fetch(`/api/recipes?${params.toString()}`);
                if (res.ok) {
                    this.recipes = await res.json();
                    this.applyRecipeSorting();
                    if (this.selectedRecipe) {
                        const match = this.recipes.find(r => r.id === this.selectedRecipe.id);
                        if (match) {
                            this.selectedRecipe.image_filename = match.image_filename;
                            this.selectedRecipe.is_ai_image = match.is_ai_image;
                        }
                    }
                }
            } catch (err) {
                console.error('Error fetching recipes:', err);
            } finally {
                this.isLoadingRecipes = false;
            }
        },

        applyRecipeSorting() {
            if (this.sortBy === 'name') {
                this.recipes.sort((a, b) => a.name.localeCompare(b.name));
            } else if (this.sortBy === 'time') {
                this.recipes.sort((a, b) => (a.total_time_minutes || 999) - (b.total_time_minutes || 999));
            } else if (this.sortBy === 'fav') {
                this.recipes.sort((a, b) => (b.favorite || 0) - (a.favorite || 0));
            }
        },

        async fetchCategories() {
            try {
                const res = await fetch('/api/recipes/categories');
                if (res.ok) {
                    this.categories = await res.json();
                }
            } catch (err) {
                console.error('Error fetching categories:', err);
            }
        },

        async fetchTags() {
            try {
                const res = await fetch('/api/recipes/tags');
                if (res.ok) {
                    this.availableTags = await res.json();
                }
            } catch (err) {
                console.error('Error fetching tags:', err);
            }
        },

        toggleTagFilter(tag) {
            if (this.selectedTag === tag) {
                this.selectedTag = '';
            } else {
                this.selectedTag = tag;
            }
            this.fetchRecipes();
        },

        get filteredTagSuggestions() {
            if (!this.newTagInput || !this.selectedRecipe) return [];
            const query = this.newTagInput.trim().toLowerCase().replace(/^#/, '');
            if (!query) return [];

            const existing = new Set((this.selectedRecipe.keywords || []).map(t => String(t).toLowerCase().replace(/^#/, '')));

            const matches = (this.availableTags || [])
                .filter(t => {
                    const cleanTag = String(t.tag || '').toLowerCase().replace(/^#/, '');
                    return !existing.has(cleanTag) && cleanTag.includes(query);
                })
                .sort((a, b) => {
                    const cleanA = String(a.tag || '').toLowerCase().replace(/^#/, '');
                    const cleanB = String(b.tag || '').toLowerCase().replace(/^#/, '');
                    const startsA = cleanA.startsWith(query);
                    const startsB = cleanB.startsWith(query);
                    if (startsA && !startsB) return -1;
                    if (!startsA && startsB) return 1;
                    return (b.count || 0) - (a.count || 0);
                });

            return matches.slice(0, 8);
        },

        handleTagInputKeydown(e) {
            const suggestions = this.filteredTagSuggestions;

            if (e.key === 'ArrowDown') {
                if (!this.tagAutocompleteOpen) {
                    this.tagAutocompleteOpen = true;
                    this.tagAutocompleteIndex = 0;
                } else if (suggestions.length > 0) {
                    this.tagAutocompleteIndex = (this.tagAutocompleteIndex + 1) % suggestions.length;
                }
                e.preventDefault();
                return;
            }

            if (e.key === 'ArrowUp') {
                if (this.tagAutocompleteOpen && suggestions.length > 0) {
                    this.tagAutocompleteIndex = (this.tagAutocompleteIndex - 1 + suggestions.length) % suggestions.length;
                    e.preventDefault();
                }
                return;
            }

            if (e.key === 'Enter') {
                e.preventDefault();
                if (this.tagAutocompleteOpen && this.tagAutocompleteIndex >= 0 && suggestions[this.tagAutocompleteIndex]) {
                    this.addTagToCurrentRecipe(suggestions[this.tagAutocompleteIndex].tag);
                } else {
                    this.addTagToCurrentRecipe();
                }
                this.tagAutocompleteOpen = false;
                this.tagAutocompleteIndex = -1;
                return;
            }

            if (e.key === 'Tab') {
                if (this.tagAutocompleteOpen && suggestions.length > 0) {
                    e.preventDefault();
                    const target = this.tagAutocompleteIndex >= 0 ? suggestions[this.tagAutocompleteIndex] : suggestions[0];
                    this.addTagToCurrentRecipe(target.tag);
                    this.tagAutocompleteOpen = false;
                    this.tagAutocompleteIndex = -1;
                }
                return;
            }

            if (e.key === 'Escape') {
                this.tagAutocompleteOpen = false;
                this.tagAutocompleteIndex = -1;
                return;
            }
        },

        selectTagSuggestion(tag) {
            this.addTagToCurrentRecipe(tag);
            this.tagAutocompleteOpen = false;
            this.tagAutocompleteIndex = -1;
        },

        async addTagToCurrentRecipe(explicitTag = null) {
            if (!this.selectedRecipe) return;
            const tagToAdd = (explicitTag || this.newTagInput || '').trim();
            if (!tagToAdd) return;

            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/tags`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ tag: tagToAdd })
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.newTagInput = '';
                    this.tagAutocompleteOpen = false;
                    this.tagAutocompleteIndex = -1;
                    this.showToast(`🏷️ Tag added: ${tagToAdd.startsWith('#') ? tagToAdd : '#' + tagToAdd}`);
                    this.fetchTags();
                    this.fetchRecipes(true);
                } else {
                    const err = await res.json().catch(() => ({}));
                    this.showToast(`⚠️ ${err.detail || 'Could not add tag'}`);
                }
            } catch (err) {
                console.error('Error adding tag:', err);
                this.showToast('⚠️ Error adding tag');
            }
        },

        async removeTagFromCurrentRecipe(tag) {
            if (!this.selectedRecipe) return;
            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/tags/${encodeURIComponent(tag)}`, {
                    method: 'DELETE'
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.showToast(`🗑️ Removed tag: ${tag}`);
                    this.fetchTags();
                    this.fetchRecipes(true);
                }
            } catch (err) {
                console.error('Error removing tag:', err);
            }
        },

        async autoTagCurrentRecipe() {
            if (!this.selectedRecipe) return;
            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/auto-tag`, {
                    method: 'POST'
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.showToast('✨ Smart tags refreshed!');
                    this.fetchTags();
                    this.fetchRecipes(true);
                }
            } catch (err) {
                console.error('Error auto-tagging recipe:', err);
            }
        },

        openRecipe(recipe, targetServings = null, updateUrl = true) {
            this.selectedRecipe = recipe;
            this.newTagInput = '';
            this.tagAutocompleteOpen = false;
            this.tagAutocompleteIndex = -1;
            this.recipeBaseYield = this.parseYieldToNumber(recipe ? recipe.recipe_yield : null);
            this.recipeServings = targetServings !== null ? targetServings : this.recipeBaseYield;
            this.updateScaleFromServings();
            this.cookMode = false;
            this.cookStepIndex = 0;
            this.cookIngredientsOpen = false;
            this.showTagManager = false;
            this.preppedIngredients = {};
            this.completedSteps = {};
            this.recipeModalOpen = true;

            if (recipe && recipe.id) {
                const recipePath = `/recipes/${encodeURIComponent(recipe.id)}`;
                if (updateUrl && window.location.pathname !== recipePath) {
                    window.history.pushState({ recipeId: recipe.id }, '', recipePath);
                }
                document.title = `${recipe.name} — The Recipe Box`;
            }
        },

        async shareRecipe(recipe) {
            if (!recipe || !recipe.id) return;
            const url = `${window.location.origin}/recipes/${encodeURIComponent(recipe.id)}`;
            if (navigator.share) {
                try {
                    await navigator.share({
                        title: recipe.name,
                        text: recipe.name,
                        url
                    });
                    return;
                } catch (err) {
                    if (err && err.name === 'AbortError') return;
                }
            }
            try {
                await navigator.clipboard.writeText(url);
                this.showToast('Recipe link copied');
            } catch (err) {
                const ta = document.createElement('textarea');
                ta.value = url;
                ta.style.position = 'fixed';
                ta.style.opacity = '0';
                document.body.appendChild(ta);
                ta.select();
                document.execCommand('copy');
                document.body.removeChild(ta);
                this.showToast('Recipe link copied');
            }
        },

        isDisplayTag(tag) {
            if (!tag) return false;
            const clean = String(tag).toLowerCase().replace(/^#/, '').trim();
            if (!clean) return false;
            const hidden = new Set(['ai-generated', 'imported', 'photo-import', 'manual']);
            if (hidden.has(clean)) return false;
            // Hide scraped long SEO slugs (e.g. #15-minute-chickpea-peanut-butter-curry)
            if (clean.length > 20 || (clean.match(/-/g) || []).length >= 3) return false;
            return true;
        },

        get curatedTags() {
            return (this.availableTags || [])
                .filter(t => this.isDisplayTag(t.tag) && (t.count || 0) >= 2)
                .slice(0, 12);
        },

        getCardTags(recipe) {
            return (recipe?.keywords || []).filter(t => this.isDisplayTag(t)).slice(0, 2);
        },

        get tonightsDinner() {
            if (!this.planEntries || !this.planEntries.length) return null;
            const now = new Date();
            const todayIso = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
            const todays = this.planEntries.filter(e => e.date === todayIso);
            if (!todays.length) return null;
            const pick = todays.find(e => e.slot === 'dinner') || todays[0];
            const recipe = pick.recipe || (pick.recipe_id ? this.recipes.find(r => r.id === pick.recipe_id) : null);
            return { entry: pick, recipe };
        },

        get activeTimersList() {
            return Object.entries(this.activeTimers || {}).map(([id, t]) => ({ id, ...t }));
        },

        prevCookStep() {
            if (this.cookStepIndex > 0) this.cookStepIndex--;
        },

        nextCookStep() {
            const total = (this.selectedRecipe?.instructions || []).length;
            if (this.cookStepIndex < total - 1) {
                this.completedSteps[this.cookStepIndex] = true;
                this.cookStepIndex++;
            } else {
                this.completedSteps[this.cookStepIndex] = true;
                this.disableCookMode();
                this.showToast('Dinner is served!');
            }
        },

        setRecipeServings(val) {
            const parsed = parseInt(val);
            const num = isNaN(parsed) ? (this.recipeBaseYield || 4) : Math.max(1, Math.min(100, parsed));
            this.recipeServings = num;
            this.updateScaleFromServings();
        },

        updateScaleFromServings() {
            const base = this.recipeBaseYield || 4;
            const current = Math.max(1, parseInt(this.recipeServings) || 1);
            this.recipeScale = current / base;
        },

        openScheduleFromRecipe(recipe) {
            if (!recipe) return;
            const todayIso = new Date().toISOString().split('T')[0];
            this.planTargetDate = todayIso;
            this.planTargetSlot = 'dinner';
            this.planSearchQuery = '';
            this.planCustomTitle = '';
            this.planServings = this.recipeServings || this.parseYieldToNumber(recipe.recipe_yield) || 2;
            this.planModalOpen = true;
        },

        async openRecipeById(recipeId, targetServings = null, updateUrl = true) {
            if (!recipeId) return;
            const existing = this.recipes.find(r => r.id === recipeId);
            if (existing) {
                this.openRecipe(existing, targetServings, updateUrl);
                return;
            }
            try {
                const res = await fetch(`/api/recipes/${encodeURIComponent(recipeId)}`);
                if (res.ok) {
                    const full = await res.json();
                    this.openRecipe(full, targetServings, updateUrl);
                } else if (res.status === 404) {
                    this.showToast('⚠️ Recipe not found in library. Tap "Save to Library" in chat first!');
                }
            } catch (err) {
                console.error('Failed to open recipe by ID', err);
            }
        },

        closeRecipe(updateUrl = true) {
            this.recipeModalOpen = false;
            this.disableCookMode();
            this.selectedRecipe = null;
            document.title = 'The Recipe Box';
            if (updateUrl && window.location.pathname.startsWith('/recipes/')) {
                const targetPath = this.getTabPath(this.currentTab);
                window.history.pushState({ tab: this.currentTab }, '', targetPath);
            }
        },

        async toggleRecipeFav(recipe, event) {
            if (event) event.stopPropagation();
            try {
                const res = await fetch(`/api/recipes/${recipe.id}/favorite`, { method: 'POST' });
                if (res.ok) {
                    const updated = await res.json();
                    recipe.favorite = updated.favorite;
                    if (this.selectedRecipe && this.selectedRecipe.id === recipe.id) {
                        this.selectedRecipe.favorite = updated.favorite;
                    }
                    this.showToast(updated.favorite ? 'Added to favorites ❤️' : 'Removed from favorites');
                }
            } catch (err) {
                this.showToast('Failed to update favorite');
            }
        },

        async deleteCurrentRecipe() {
            if (!this.selectedRecipe) return;
            if (!confirm(`Are you sure you want to delete "${this.selectedRecipe.name}"?`)) return;

            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}`, { method: 'DELETE' });
                if (res.ok) {
                    this.showToast('Recipe deleted');
                    this.closeRecipe();
                    this.fetchRecipes();
                }
            } catch (err) {
                this.showToast('Failed to delete recipe');
            }
        },

        // --- Cook Mode & Screen Wake Lock ---
        async toggleCookMode() {
            this.cookMode = !this.cookMode;
            if (this.cookMode) {
                this.cookStepIndex = 0;
                this.cookIngredientsOpen = false;
                await this.requestWakeLock();
                this.showToast('Cook mode on — screen will stay awake');
            } else {
                this.disableCookMode();
                this.showToast('Cook mode off');
            }
        },

        async requestWakeLock() {
            if ('wakeLock' in navigator) {
                try {
                    this.wakeLockSentinel = await navigator.wakeLock.request('screen');
                } catch (err) {
                    console.log('Wake Lock request error:', err);
                }
            }
        },

        disableCookMode() {
            this.cookMode = false;
            if (this.wakeLockSentinel) {
                this.wakeLockSentinel.release().catch(() => {});
                this.wakeLockSentinel = null;
            }
        },

        parseYieldToNumber(rawYield) {
            if (!rawYield) return 4;
            const s = String(rawYield).trim();
            const rangeMatch = s.match(/(\d+(?:\.\d+)?)\s*(?:–|-|to)\s*(\d+(?:\.\d+)?)/i);
            if (rangeMatch) return Math.round(parseFloat(rangeMatch[1])) || 4;
            const singleMatch = s.match(/(\d+(?:\.\d+)?)/);
            if (singleMatch) return Math.round(parseFloat(singleMatch[1])) || 4;
            return 4;
        },

        formatServings(rawYield) {
            if (!rawYield) return 'Serves 4';
            const s = String(rawYield).trim();
            if (!s) return 'Serves 4';
            if (/^\d+$/.test(s)) {
                return 'Serves ' + s;
            }
            const m = s.match(/^(\d+)\s*(?:servings?|people|portions?)$/i);
            if (m) {
                return 'Serves ' + m[1];
            }
            if (/^serves\b/i.test(s)) {
                return s;
            }
            return 'Serves ' + s;
        },

        getScaledServings(rawYield) {
            const scale = this.recipeScale || 1.0;
            if (!rawYield) {
                const scaled = 4 * scale;
                return (Math.round(scaled * 10) / 10).toString();
            }
            const s = String(rawYield).trim();
            
            // Check range e.g. '4-6', '4 to 6', 'serves 4-6'
            const rangeMatch = s.match(/(\d+)\s*(?:–|-|to)\s*(\d+)/i);
            if (rangeMatch) {
                const n1 = parseFloat(rangeMatch[1]);
                const n2 = parseFloat(rangeMatch[2]);
                const s1 = Math.round(n1 * scale * 10) / 10;
                const s2 = Math.round(n2 * scale * 10) / 10;
                const sep = s.includes('to') ? ' to ' : '–';
                return s1 + sep + s2;
            }
            
            // Check single number with optional unit e.g. '4', '4 servings', '24 cookies'
            const singleMatch = s.match(/(\d+(?:\.\d+)?)\s*(.*)/);
            if (singleMatch) {
                const num = parseFloat(singleMatch[1]);
                const unit = singleMatch[2].trim();
                const scaled = Math.round(num * scale * 10) / 10;
                if (!unit || /^(?:servings?|people|portions?)$/i.test(unit)) {
                    return scaled.toString();
                }
                return scaled + ' ' + unit;
            }
            
            return s;
        },

        formatScaledNumber(num) {
            const tolerance = 0.02;
            const whole = Math.floor(num);
            const frac = num - whole;
            
            const fracMap = [
                { val: 0.125, str: '⅛' },
                { val: 0.25,  str: '¼' },
                { val: 0.333, str: '⅓' },
                { val: 0.5,   str: '½' },
                { val: 0.666, str: '⅔' },
                { val: 0.75,  str: '¾' }
            ];
            
            for (const f of fracMap) {
                if (Math.abs(frac - f.val) < tolerance) {
                    return whole > 0 ? (whole + ' ' + f.str) : f.str;
                }
            }
            
            if (Math.abs(frac) < tolerance || Math.abs(frac - 1.0) < tolerance) {
                return Math.round(num).toString();
            }
            
            return (Math.round(num * 10) / 10).toString();
        },

        parseNumberToken(token) {
            const fractions = {'½': 0.5, '⅓': 0.333, '⅔': 0.666, '¼': 0.25, '¾': 0.75, '⅛': 0.125};
            let val = 0;
            let clean = token.trim();
            for (let [char, fval] of Object.entries(fractions)) {
                if (clean.includes(char)) {
                    clean = clean.replace(char, '').trim();
                    val += fval;
                }
            }
            if (clean) {
                if (clean.includes('/')) {
                    const [n, d] = clean.split('/');
                    val += parseFloat(n) / parseFloat(d);
                } else {
                    val += parseFloat(clean);
                }
            }
            return val;
        },

        // Dynamic Ingredient Quantity Scaler
        scaleIngredient(raw) {
            if (!raw) return '';
            if (this.recipeScale === 1.0) return raw;

            // Check for optional leading prefix like 'About ' or 'Around '
            const prefixMatch = raw.match(/^(About\s+|Around\s+)/i);
            const prefix = prefixMatch ? prefixMatch[0] : '';
            const body = raw.slice(prefix.length);

            // 1. Range match: e.g. '6–8', '6-8', '4 to 6'
            const rangeMatch = body.match(/^([\d\.\/½⅓⅔¼¾⅛]+)\s*(?:–|-|to)\s*([\d\.\/½⅓⅔¼¾⅛]+)(.*)$/i);
            if (rangeMatch) {
                const v1 = this.parseNumberToken(rangeMatch[1]);
                const v2 = this.parseNumberToken(rangeMatch[2]);
                const s1 = this.formatScaledNumber(v1 * this.recipeScale);
                const s2 = this.formatScaledNumber(v2 * this.recipeScale);
                const sep = rangeMatch[0].includes('to') ? ' to ' : (rangeMatch[0].includes('–') ? '–' : '-');
                return prefix + s1 + sep + s2 + rangeMatch[3];
            }

            // 2. Mixed fraction match: e.g. '1 1/2', '2 ½'
            const mixedMatch = body.match(/^(\d+)\s+([\d\/½⅓⅔¼¾⅛]+)(.*)$/);
            if (mixedMatch) {
                const whole = parseFloat(mixedMatch[1]);
                const frac = this.parseNumberToken(mixedMatch[2]);
                const total = (whole + frac) * this.recipeScale;
                return prefix + this.formatScaledNumber(total) + mixedMatch[3];
            }

            // 3. Simple leading number/fraction: e.g. '28 g', '1/2 tsp', '2 x 400g'
            const singleMatch = body.match(/^([\d\.\/½⅓⅔¼¾⅛]+)(.*)$/);
            if (singleMatch) {
                const val = this.parseNumberToken(singleMatch[1]);
                if (!isNaN(val) && val > 0) {
                    const scaled = this.formatScaledNumber(val * this.recipeScale);
                    return prefix + scaled + singleMatch[2];
                }
            }

            return raw;
        },

        // In-Step Countdown Timer Logic
        extractTimersFromText(text) {
            const matches = [];
            const regex = /(\d+)\s*(?:minutes?|mins?|hours?|hrs?|h|m)\b/gi;
            let m;
            while ((m = regex.exec(text)) !== null) {
                const raw = m[0];
                let seconds = 0;
                if (/hour|hr|h/i.test(raw)) {
                    seconds = parseInt(m[1]) * 3600;
                } else {
                    seconds = parseInt(m[1]) * 60;
                }
                matches.push({ label: raw, seconds });
            }
            return matches;
        },

        startStepTimer(timerId, label, totalSeconds) {
            if (this.activeTimers[timerId]) {
                clearInterval(this.activeTimers[timerId].intervalId);
                delete this.activeTimers[timerId];
                return;
            }

            const timerObj = {
                label,
                totalSeconds,
                secondsLeft: totalSeconds,
                intervalId: null
            };

            timerObj.intervalId = setInterval(() => {
                if (this.activeTimers[timerId]) {
                    this.activeTimers[timerId].secondsLeft--;
                    if (this.activeTimers[timerId].secondsLeft <= 0) {
                        clearInterval(this.activeTimers[timerId].intervalId);
                        this.triggerTimerAlarm(label);
                        delete this.activeTimers[timerId];
                    }
                }
            }, 1000);

            this.activeTimers[timerId] = timerObj;
            this.showToast(`⏱️ Timer started for ${label}`);
        },

        formatTimerSeconds(seconds) {
            const m = Math.floor(seconds / 60);
            const s = seconds % 60;
            return `${m}:${s < 10 ? '0' : ''}${s}`;
        },

        triggerTimerAlarm(label) {
            // Audio beep via Web Audio API (no external file required)
            try {
                const audioCtx = new (window.AudioContext || window.webkitAudioContext)();
                const osc = audioCtx.createOscillator();
                const gain = audioCtx.createGain();
                osc.type = 'sine';
                osc.frequency.setValueAtTime(880, audioCtx.currentTime); // A5 note
                gain.gain.setValueAtTime(0.5, audioCtx.currentTime);
                osc.connect(gain);
                gain.connect(audioCtx.destination);
                osc.start();
                osc.stop(audioCtx.currentTime + 1.2);
            } catch (e) {}

            if ('vibrate' in navigator) {
                navigator.vibrate([300, 150, 300, 150, 300]);
            }
            alert(`⏰ Timer Finished: ${label}!`);
        },

        // --- Recipe Import ---
        async pasteFromClipboard() {
            try {
                if (navigator.clipboard && navigator.clipboard.readText) {
                    const text = await navigator.clipboard.readText();
                    if (text && (text.startsWith('http://') || text.startsWith('https://'))) {
                        this.importUrl = text.trim();
                        this.showToast('📋 Pasted recipe URL from clipboard!');
                    } else if (text) {
                        this.importUrl = text.trim();
                    } else {
                        this.showToast('Clipboard is empty');
                    }
                } else {
                    this.showToast('Clipboard access not supported by browser');
                }
            } catch (err) {
                this.showToast('Please paste manually');
            }
        },

        async submitImport() {

            if (!this.importUrl.trim()) return;
            this.isImporting = true;
            try {
                const res = await fetch('/api/recipes/import', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ url: this.importUrl.trim() })
                });

                if (res.ok) {
                    const saved = await res.json();
                    this.showToast(`✅ Imported "${saved.name}"!`);
                    this.importUrl = '';
                    this.importModalOpen = false;
                    this.fetchRecipes();
                    this.openRecipe(saved);
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    alert(`Failed to import: ${errMsg}`);
                }
            } catch (err) {
                alert(`Import failed: ${err.message}`);
            } finally {
                this.isImporting = false;
            }
        },

        handlePhotoSelected(event) {
            const file = event.target.files && event.target.files[0];
            if (!file) return;
            this.photoFile = file;
            if (this.photoPreviewUrl) {
                URL.revokeObjectURL(this.photoPreviewUrl);
            }
            this.photoPreviewUrl = URL.createObjectURL(file);
        },

        clearSelectedPhoto() {
            this.photoFile = null;
            if (this.photoPreviewUrl) {
                URL.revokeObjectURL(this.photoPreviewUrl);
                this.photoPreviewUrl = null;
            }
            if (this.$refs.photoInput) {
                this.$refs.photoInput.value = '';
            }
        },

        async submitPhotoImport() {
            if (!this.photoFile) return;
            this.isImporting = true;
            this.photoImportStatus = 'Extracting recipe details with AI...';
            try {
                const formData = new FormData();
                formData.append('file', this.photoFile);
                formData.append('generate_hero', this.generateHeroImage ? 'true' : 'false');

                if (this.generateHeroImage) {
                    setTimeout(() => {
                        if (this.isImporting) {
                            this.photoImportStatus = 'Creating appetizing hero photograph with AI...';
                        }
                    }, 4000);
                }

                const res = await fetch('/api/recipes/import-photo', {
                    method: 'POST',
                    body: formData
                });

                if (res.ok) {
                    const saved = await res.json();
                    this.showToast(`✅ Added "${saved.name}"!`);
                    this.clearSelectedPhoto();
                    this.photoImportStatus = '';
                    this.importModalOpen = false;
                    await this.fetchRecipes();
                    this.openRecipe(saved);
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    alert(`Failed to import recipe photo: ${errMsg}`);
                }
            } catch (err) {
                alert(`Error processing recipe photo: ${err.message}`);
            } finally {
                this.isImporting = false;
                this.photoImportStatus = '';
            }
        },

        async regenerateHeroPhoto(recipeId) {
            if (!recipeId || this.isGeneratingHero) return;
            this.isGeneratingHero = true;
            try {
                const res = await fetch(`/api/recipes/${recipeId}/generate-hero`, { method: 'POST' });
                if (res.ok) {
                    const updated = await res.json();
                    if (this.selectedRecipe && this.selectedRecipe.id === recipeId) {
                        this.selectedRecipe.image_filename = updated.image_filename;
                        this.selectedRecipe.is_ai_image = true;
                    }
                    const idx = this.recipes.findIndex(r => r.id === recipeId);
                    if (idx !== -1) {
                        this.recipes[idx].image_filename = updated.image_filename;
                        this.recipes[idx].is_ai_image = true;
                    }
                    this.fetchRecipes(true);
                    this.showToast('✨ New hero photo generated!');
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    this.showToast(`Could not generate photo: ${errMsg}`);
                }
            } catch (err) {
                this.showToast(`Error generating hero photo: ${err.message}`);
            } finally {
                this.isGeneratingHero = false;
            }
        },

        formatLocalDate(d) {
            const year = d.getFullYear();
            const month = String(d.getMonth() + 1).padStart(2, '0');
            const day = String(d.getDate()).padStart(2, '0');
            return `${year}-${month}-${day}`;
        },

        // --- Meal Planner ---
        calculateWeekDays() {
            const today = new Date();
            const dayOfWeek = today.getDay(); // 0 = Sunday, 1 = Monday, ...
            const mondayOffset = dayOfWeek === 0 ? -6 : 1 - dayOfWeek;
            
            const startOfWeek = new Date(today);
            startOfWeek.setDate(today.getDate() + mondayOffset + (this.weekOffset * 7));

            const days = [];
            const todayIso = this.formatLocalDate(today);

            for (let i = 0; i < 7; i++) {
                const d = new Date(startOfWeek);
                d.setDate(startOfWeek.getDate() + i);
                const isoStr = this.formatLocalDate(d);
                const dayName = d.toLocaleDateString('en-US', { weekday: 'short' });
                const monthDay = d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
                const isToday = isoStr === todayIso;

                days.push({
                    iso: isoStr,
                    dayName,
                    monthDay,
                    isToday
                });
            }
            this.weekDays = days;
        },


        changeWeek(delta) {
            this.weekOffset += delta;
            this.calculateWeekDays();
            this.fetchPlan();
        },

        resetToCurrentWeek() {
            this.weekOffset = 0;
            this.calculateWeekDays();
            this.fetchPlan();
        },

        async fetchPlan(silent = false) {
            if (!silent) this.isLoadingPlan = true;
            try {
                const start = this.weekDays[0].iso;
                const end = this.weekDays[6].iso;
                const res = await fetch(`/api/plan?start_date=${start}&end_date=${end}`);
                if (res.ok) {
                    this.planEntries = await res.json();
                }
            } catch (err) {
                console.error('Error fetching plan:', err);
            } finally {
                this.isLoadingPlan = false;
            }
        },

        getEntriesForDaySlot(dateStr, slot) {
            return this.planEntries.filter(p => p.date === dateStr && p.slot === slot);
        },

        openAddMealModal(dateStr, slot = 'dinner', preselectedRecipe = null) {
            this.planTargetDate = dateStr;
            this.planTargetSlot = slot;
            this.planSearchQuery = '';
            this.planCustomTitle = '';
            this.planServings = preselectedRecipe ? (this.parseYieldToNumber(preselectedRecipe.recipe_yield) || 2) : 2;
            this.planModalOpen = true;
        },

        async scheduleRecipe(recipe, customServings = null) {
            try {
                const serv = customServings || this.planServings || (recipe ? this.parseYieldToNumber(recipe.recipe_yield) : 2) || 2;
                const res = await fetch('/api/plan', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        date: this.planTargetDate,
                        slot: this.planTargetSlot,
                        recipe_id: recipe ? recipe.id : null,
                        custom_title: recipe ? null : this.planCustomTitle.trim(),
                        servings: serv
                    })
                });
                if (res.ok) {
                    this.showToast('Meal scheduled');
                    this.planModalOpen = false;
                    this.fetchPlan();
                }
            } catch (err) {
                this.showToast('Failed to schedule meal');
            }
        },

        async updateEntryServings(entry, newServings) {
            if (!entry) return;
            const target = Math.max(1, Math.min(99, parseInt(newServings) || 1));
            if (target === entry.servings) return;
            const oldServings = entry.servings || 2;
            entry.servings = target;
            try {
                const res = await fetch(`/api/plan/${entry.id}`, {
                    method: 'PATCH',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ servings: target })
                });
                if (!res.ok) {
                    entry.servings = oldServings;
                    this.showToast('Failed to update servings');
                }
            } catch (err) {
                entry.servings = oldServings;
                this.showToast('Failed to update servings');
            }
        },

        async deleteMealEntry(entryId, event) {
            if (event) event.stopPropagation();
            try {
                const res = await fetch(`/api/plan/${entryId}`, { method: 'DELETE' });
                if (res.ok) {
                    this.showToast('Meal removed');
                    this.fetchPlan();
                }
            } catch (err) {
                this.showToast('Failed to remove meal');
            }
        },

        async generateGroceriesFromWeek() {
            this.isGeneratingGroceries = true;
            try {
                const start = this.weekDays[0].iso;
                const end = this.weekDays[6].iso;
                const res = await fetch('/api/groceries/generate', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ start_date: start, end_date: end, clear_existing: false })
                });
                if (res.ok) {
                    const data = await res.json();
                    const count = data.items ? data.items.length : (Array.isArray(data) ? data.length : 0);
                    this.isAiOptimizingGroceries = true;
                    if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                    this._rationalizeTimeout = setTimeout(() => {
                        this.isAiOptimizingGroceries = false;
                        this.fetchGroceries(true);
                    }, 35000);
                    this.currentTab = 'groceries';
                    this.fetchGroceries(true);
                    this.showToast(`🛒 Added ${count} items! AI is optimizing...`);
                } else {
                    this.showToast('Failed to generate grocery list');
                }
            } catch (err) {
                this.showToast(`Error: ${err.message}`);
            } finally {
                this.isGeneratingGroceries = false;
            }
        },

        // --- Grocery List ---
        async fetchGroceries(silent = false) {
            if (!silent) this.isLoadingGroceries = true;
            try {
                const res = await fetch('/api/groceries');
                if (res.ok) {
                    this.groceryItems = await res.json();
                }
            } catch (err) {
                console.error('Error fetching groceries:', err);
            } finally {
                this.isLoadingGroceries = false;
            }
        },

        get activeGroceries() {
            return this.groceryItems.filter(i => !i.is_pantry_staple);
        },

        get pantryStaples() {
            return this.groceryItems.filter(i => i.is_pantry_staple);
        },

        get groupedAisles() {
            const groups = {};
            for (const item of this.activeGroceries) {
                const aisle = item.aisle || 'Other';
                if (!groups[aisle]) groups[aisle] = [];
                groups[aisle].push(item);
            }
            for (const aisle of Object.keys(groups)) {
                groups[aisle].sort((a, b) => Number(Boolean(a.checked)) - Number(Boolean(b.checked)));
            }
            return groups;
        },

        get checkedCount() {
            return this.groceryItems.filter(i => i.checked).length;
        },

        async toggleGroceryItem(item) {
            // Optimistic UI update
            item.checked = item.checked ? 0 : 1;
            try {
                await fetch(`/api/groceries/${item.id}/toggle`, { method: 'POST' });
            } catch (err) {
                this.fetchGroceries(true);
            }
        },

        async addCustomGrocery() {
            if (!this.newGroceryName.trim()) return;
            const name = this.newGroceryName.trim();
            const aisle = this.newGroceryAisle;
            this.newGroceryName = '';
            try {
                const res = await fetch('/api/groceries', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ name, aisle })
                });
                if (res.ok) {
                    this.fetchGroceries(true);
                }
            } catch (err) {
                this.showToast('Failed to add item');
            }
        },

        async deleteGrocery(item, event) {
            if (event) event.stopPropagation();
            try {
                await fetch(`/api/groceries/${item.id}`, { method: 'DELETE' });
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to delete item');
            }
        },

        async rationalizeGroceries() {
            this.isAiOptimizingGroceries = true;
            if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
            this._rationalizeTimeout = setTimeout(() => {
                this.isAiOptimizingGroceries = false;
                this.fetchGroceries(true);
            }, 180000);

            try {
                const res = await fetch('/api/groceries/rationalize', { method: 'POST' });
                if (res.ok) {
                    this.showToast('✨ Merging and organising your list...');
                } else {
                    if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                    this.isAiOptimizingGroceries = false;
                    this.showToast('Could not optimize grocery list');
                }
            } catch (err) {
                if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                this.isAiOptimizingGroceries = false;
                this.showToast(`Error: ${err.message}`);
            }
        },


        async clearCheckedGroceries() {

            try {
                await fetch('/api/groceries/clear-checked', { method: 'POST' });
                this.showToast('Checked items cleared');
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to clear items');
            }
        },

        async clearAllGroceries() {
            if (!confirm('Clear entire grocery list?')) return;
            try {
                await fetch('/api/groceries/clear-all', { method: 'POST' });
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to clear list');
            }
        },

        async copyGroceryList() {
            const active = this.activeGroceries.filter(i => !i.checked);
            if (active.length === 0) {
                this.showToast('No unchecked items to copy');
                return;
            }
            const groups = {};
            for (const item of active) {
                const aisle = item.aisle || 'Other';
                if (!groups[aisle]) groups[aisle] = [];
                let nameStr = item.name;
                if (!nameStr.match(/^\d/)) {
                    const qtyStr = (item.quantity ? item.quantity + ' ' + (item.unit ? item.unit + ' ' : '') : '');
                    nameStr = qtyStr + nameStr;
                }
                groups[aisle].push(nameStr);
            }

            let text = '🛒 Grocery List:\n';
            for (const [aisle, items] of Object.entries(groups)) {
                text += `\n*${aisle}*\n`;
                for (const it of items) {
                    text += `• ${it}\n`;
                }
            }

            try {
                if (navigator.clipboard && navigator.clipboard.writeText) {
                    await navigator.clipboard.writeText(text.trim());
                    this.showToast('📋 Copied grocery list to clipboard!');
                } else {
                    const textarea = document.createElement('textarea');
                    textarea.value = text.trim();
                    document.body.appendChild(textarea);
                    textarea.select();
                    document.execCommand('copy');
                    document.body.removeChild(textarea);
                    this.showToast('📋 Copied grocery list to clipboard!');
                }
            } catch (e) {
                this.showToast('Could not copy to clipboard');
            }
        },

        // --- Gemini AI Assistant Chat ---
        initChat() {
            try {
                const saved = localStorage.getItem('chef_chat_history');
                if (saved) {
                    const parsed = JSON.parse(saved);
                    if (Array.isArray(parsed) && parsed.length > 0) {
                        this.chatMessages = parsed;
                    }
                }
            } catch (e) {}
        },

        saveChat() {
            try {
                localStorage.setItem('chef_chat_history', JSON.stringify(this.chatMessages));
            } catch (e) {}
        },

        clearChat() {
            this.stopChat();
            this.editingChatIndex = null;
            this.editingChatText = '';
            this.chatMessages = [
                {
                    role: 'model',
                    content: 'Hello! What are we cooking? Ask for dinner ideas from The Recipe Box, ingredient swaps, or a weekly meal plan.'
                }
            ];
            try {
                localStorage.removeItem('chef_chat_history');
            } catch (e) {}
            this.showToast('Chat history cleared');
        },

        stopChat() {
            if (this.chatAbortController) {
                this.chatAbortController.abort();
                this.chatAbortController = null;
            }
        },

        startEditChat(index) {
            const msg = this.chatMessages[index];
            if (!msg) return;
            this.editingChatIndex = index;
            this.editingChatText = msg.content;
        },

        cancelEditChat() {
            this.editingChatIndex = null;
            this.editingChatText = '';
        },

        async saveEditChat(index) {
            const updatedText = this.editingChatText.trim();
            if (!updatedText) return;
            if (this.isChatLoading) {
                this.stopChat();
            }
            this.chatMessages = this.chatMessages.slice(0, index);
            this.editingChatIndex = null;
            this.editingChatText = '';
            await this.sendChatMessage(updatedText);
        },

        scrollChatToBottom(smooth = false) {
            this.$nextTick(() => {
                requestAnimationFrame(() => {
                    const box = document.getElementById('chat-scroll-box');
                    if (!box) return;
                    if (smooth && box.scrollTo) {
                        box.scrollTo({ top: box.scrollHeight, behavior: 'smooth' });
                    } else {
                        box.scrollTop = box.scrollHeight;
                    }
                    this.chatAtBottom = true;
                });
            });
        },

        onChatScroll(e) {
            const el = e.target;
            if (!el) return;
            const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
            this.chatAtBottom = distanceFromBottom < 100;
        },

        async sendChatMessage(customPrompt = null) {
            const promptText = customPrompt || this.chatInput.trim();
            if (!promptText || this.isChatLoading) return;

            this.chatMessages.push({ role: 'user', content: promptText });
            if (!customPrompt) this.chatInput = '';
            this.isChatLoading = true;
            this.chatAbortController = new AbortController();
            this.saveChat();

            // Scroll chat to bottom
            this.$nextTick(() => {
                const box = document.getElementById('chat-scroll-box');
                if (box) box.scrollTop = box.scrollHeight;
            });

            const requestId = (window.crypto && crypto.randomUUID)
                ? crypto.randomUUID()
                : `chat-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;

            try {
                const res = await fetch('/api/chat', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ messages: this.chatMessages, request_id: requestId }),
                    signal: this.chatAbortController.signal
                });

                if (res.ok) {
                    const data = await res.json();
                    this.chatMessages.push({
                        role: 'model',
                        content: data.reply,
                        actions: data.actions || []
                    });
                    this.saveChat();
                } else {
                    this.chatMessages.push({
                        role: 'model',
                        content: '⚠️ Failed to get response from the AI chef. Please check your AI provider configuration.'
                    });
                    this.saveChat();
                }
            } catch (err) {
                if (err.name === 'AbortError') {
                    this.showToast('Response stopped');
                } else {
                    // Mobile PWA socket drop (e.g. screen locked mid-reply) — server keeps running
                    // on a detached context, so recover the completed reply via /api/chat/status.
                    const recovered = await this.recoverChatResult(requestId);
                    if (recovered) {
                        this.chatMessages.push({
                            role: 'model',
                            content: recovered.reply,
                            actions: recovered.actions || []
                        });
                        this.saveChat();
                        this.fetchPlan(true);
                        this.fetchGroceries(true);
                    } else {
                        this.chatMessages.push({
                            role: 'model',
                            content: '⚠️ Connection was interrupted before the reply finished. Check your planner — any saved meals may already be there, or try again.'
                        });
                        this.saveChat();
                        this.fetchPlan(true);
                    }
                }
            } finally {
                this.isChatLoading = false;
                this.chatAbortController = null;
                this.$nextTick(() => {
                    const box = document.getElementById('chat-scroll-box');
                    if (box) box.scrollTop = box.scrollHeight;
                });
            }
        },

        async recoverChatResult(requestId) {
            const deadline = Date.now() + 120000; // Wait up to 2 minutes for detached server job
            while (Date.now() < deadline) {
                if (this.chatAbortController && this.chatAbortController.signal.aborted) {
                    return null;
                }
                if (document.visibilityState === 'hidden') {
                    await new Promise(resolve => {
                        const onVis = () => {
                            if (document.visibilityState === 'visible') {
                                document.removeEventListener('visibilitychange', onVis);
                                resolve();
                            }
                        };
                        document.addEventListener('visibilitychange', onVis);
                        setTimeout(() => {
                            document.removeEventListener('visibilitychange', onVis);
                            resolve();
                        }, 3000);
                    });
                    continue;
                }
                try {
                    const res = await fetch(`/api/chat/status/${encodeURIComponent(requestId)}`);
                    if (res.ok) {
                        const job = await res.json();
                        if (job.status === 'done' && job.response) {
                            return job.response;
                        }
                        if (job.status === 'error') {
                            return null;
                        }
                    } else if (res.status === 404) {
                        return null;
                    }
                } catch (e) {
                    // Network still waking up after screen unlock; keep retrying
                }
                await new Promise(r => setTimeout(r, 2000));
            }
            return null;
        },

        async executeAction(action, msgIndex, actionIndex) {
            action.loading = true;
            try {
                const res = await fetch('/api/chat/execute-action', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ action })
                });

                if (res.ok) {
                    const result = await res.json();
                    action.loading = false;
                    action.applied = true;

                    if (this.chatMessages[msgIndex]?.actions?.[actionIndex]) {
                        this.chatMessages[msgIndex].actions[actionIndex].applied = true;
                        this.chatMessages[msgIndex].actions[actionIndex].loading = false;
                    }

                    // Propagate recipe_id to any sibling actions in this message that refer to the same recipe
                    if (result.recipe_id && this.chatMessages[msgIndex]?.actions) {
                        const targetName = (result.recipe?.name || action.recipe?.name || action.recipe_name || '').toLowerCase().trim();
                        this.chatMessages[msgIndex].actions.forEach((peerAct, pIdx) => {
                            if (pIdx === actionIndex) return;
                            const peerName = (peerAct.recipe?.name || peerAct.recipe_name || '').toLowerCase().trim();
                            if (!peerAct.recipe_id && (peerName === targetName || !peerName)) {
                                peerAct.recipe_id = result.recipe_id;
                            }
                        });
                    }

                    this.chatMessages = [...this.chatMessages];
                    this.saveChat();

                    this.showToast(`✅ ${result.message}`);
                    await this.fetchPlan(true);
                    await this.fetchGroceries(true);
                    if (result.recipe_id || action.type === 'save_recipe' || action.type === 'create_recipe') {
                        await this.fetchRecipes(true);
                        if (result.recipe_id) {
                            await this.openRecipeById(result.recipe_id);
                        }
                    }
                } else {
                    action.loading = false;
                    const errData = await res.json().catch(() => ({}));
                    this.showToast(`Failed: ${errData.detail || 'Could not apply action'}`);
                }
            } catch (err) {
                action.loading = false;
                this.showToast(`Error: ${err.message}`);
            }
        },

        handleChatLinkClick(e) {
            const link = e.target.closest('a');
            if (!link) return;
            const href = link.getAttribute('href');
            if (!href) return;

            // In-app recipe link: /recipes/{id} or #recipe-{id}
            const recipeMatch = href.match(/^\/?(?:recipes\/|#recipe-)([^?#]+)/);
            if (recipeMatch) {
                e.preventDefault();
                const recipeId = recipeMatch[1];
                this.openRecipeById(recipeId);
                return;
            }

            // In-app planner link: /planner
            if (href.startsWith('/planner') || href.startsWith('#planner')) {
                e.preventDefault();
                this.currentTab = 'planner';
                try {
                    const urlObj = new URL(href, window.location.origin);
                    const dateParam = urlObj.searchParams.get('date');
                    if (dateParam && /^\d{4}-\d{2}-\d{2}$/.test(dateParam)) {
                        this.weekStart = this.getMonday(new Date(dateParam + 'T12:00:00'));
                        this.fetchPlan();
                    }
                } catch (err) {}
                return;
            }

            // In-app groceries link: /groceries
            if (href.startsWith('/groceries') || href.startsWith('#groceries')) {
                e.preventDefault();
                this.currentTab = 'groceries';
                return;
            }

            // In-app recipes catalog: /recipes
            if (href === '/recipes' || href === '#recipes') {
                e.preventDefault();
                this.currentTab = 'recipes';
                return;
            }
        },

        // ================= WAITROSE SHOPPER INTEGRATION =================
        get shopperReviewItems() {
            return (this.shopperJob?.items || []).filter(i => i.status === 'needs_review');
        },

        get shopperProcessedItems() {
            return (this.shopperJob?.items || []).filter(i => i.status !== 'needs_review');
        },

        saveShopperUrl() {
            const cleaned = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            if (!cleaned) return;
            this.shopperUrl = cleaned;
            localStorage.setItem('shopper_api_url', cleaned);
            this.showToast('Saved shopper endpoint URL');
        },

        openShopperModal() {
            this.shopperModalOpen = true;
            this.fetchShopperOrderContext();
        },

        closeShopperModal() {
            this.shopperModalOpen = false;
        },

        async fetchShopperOrderContext() {
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/waitrose/order-context`);
                if (res.ok) this.shopperOrderContext = await res.json();
            } catch (e) {}
        },

        dismissAmendOrderNotice(orderId) {
            this.dismissedAmendOrderId = String(orderId || '');
            localStorage.setItem('shopper_dismissed_amend_order_id', this.dismissedAmendOrderId);
        },

        _stopShopperStreams() {
            if (this._shopperEventSource) {
                this._shopperEventSource.close();
                this._shopperEventSource = null;
            }
            if (this._shopperPollTimer) {
                clearInterval(this._shopperPollTimer);
                this._shopperPollTimer = null;
            }
        },

        async sendToWaitrose() {
            const unchecked = this.activeGroceries.filter(i => !i.checked);
            if (unchecked.length === 0) {
                this.showToast('No unchecked items to send');
                return;
            }
            this.shopperModalOpen = true;
            this.shopperJob = null;
            this.shopperAwaitingChoice = false;
            this.shopperPendingItems = unchecked;
            this._shopperCheckedIds = new Set();
            this._stopShopperStreams();

            this.shopperLoadingContext = true;
            await this.fetchShopperOrderContext();
            this.shopperLoadingContext = false;

            const ctx = this.shopperOrderContext;
            if (ctx && ctx.amendable_order && ctx.amendable_order.order_id) {
                this.shopperTargetChoice = ctx.default_target === 'amendable' ? 'amendable' : 'new_trolley';
                this.shopperAwaitingChoice = true;
                return;
            }

            await this._submitShopperList(unchecked, ctx?.default_order_id || null);
        },

        cancelShopperChoice() {
            this.shopperAwaitingChoice = false;
            this.shopperPendingItems = [];
            this.shopperModalOpen = false;
        },

        async confirmShopperTarget() {
            const items = this.shopperPendingItems && this.shopperPendingItems.length > 0
                ? this.shopperPendingItems
                : this.activeGroceries.filter(i => !i.checked);
            const ctx = this.shopperOrderContext;
            let targetOrderId = null;
            if (this.shopperTargetChoice === 'amendable' && ctx?.amendable_order?.order_id) {
                targetOrderId = ctx.amendable_order.order_id;
            } else if (this.shopperTargetChoice === 'new_trolley') {
                targetOrderId = ctx?.pending_order_id || (ctx?.amending_order ? null : ctx?.order_id) || null;
            }
            this.shopperAwaitingChoice = false;
            await this._submitShopperList(items, targetOrderId);
        },

        async _submitShopperList(unchecked, targetOrderId) {
            this.isSendingToShopper = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const payload = {
                    list_id: `chef-${this.weekStart || 'list'}`,
                    source: 'gemini-chef',
                    skip_pantry_staples: !this.showPantryStaples,
                    items: unchecked,
                };
                if (targetOrderId) {
                    payload.target_order_id = String(targetOrderId);
                }
                const res = await fetch(`${base}/api/shopping-lists`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify(payload),
                });
                if (!res.ok) {
                    throw new Error(`HTTP ${res.status}`);
                }
                const accepted = await res.json();
                this.showToast('Sent shopping list to Waitrose shopper');
                this.subscribeShopperJob(accepted.job_id);
            } catch (err) {
                console.error('Failed to send to shopper:', err);
                this.shopperShowSettings = true;
                this.showToast(`Could not reach shopper (${err.message})`);
            } finally {
                this.isSendingToShopper = false;
            }
        },

        async _syncCheckedGroceriesFromShopper(job) {
            if (!job || !Array.isArray(job.items)) return;
            for (const item of job.items) {
                if (item.status !== 'auto_added' && item.status !== 'resolved') continue;
                if (!item.source_item_id) continue;
                const key = String(item.source_item_id);
                if (this._shopperCheckedIds.has(key)) continue;
                const match = this.groceryItems.find(g => String(g.id) === key);
                if (match && !match.checked) {
                    this._shopperCheckedIds.add(key);
                    await this.toggleGroceryItem(match);
                }
            }
        },

        subscribeShopperJob(jobId) {
            this._stopShopperStreams();
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');

            const applyJob = (job) => {
                this.shopperJob = job;
                this._syncCheckedGroceriesFromShopper(job);
            };

            const refresh = async () => {
                try {
                    const r = await fetch(`${base}/api/jobs/${jobId}`);
                    if (r.ok) {
                        const job = await r.json();
                        applyJob(job);
                        if (['needs_review', 'completed', 'failed'].includes(job.status)) {
                            if (this._shopperPollTimer) {
                                clearInterval(this._shopperPollTimer);
                                this._shopperPollTimer = null;
                            }
                        }
                    }
                } catch (e) {}
            };

            refresh();
            this._shopperPollTimer = setInterval(refresh, 1500);

            try {
                this._shopperEventSource = new EventSource(`${base}/api/jobs/${jobId}/events`);
                for (const ev of ['snapshot', 'job_needs_review', 'job_completed']) {
                    this._shopperEventSource.addEventListener(ev, (e) => {
                        applyJob(JSON.parse(e.data));
                    });
                }
                this._shopperEventSource.addEventListener('item_updated', () => refresh());
            } catch (e) {}
        },

        async resolveShopperItem(itemId, action, productId, quantity, remember) {
            if (!this.shopperJob) return;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/jobs/${this.shopperJob.job_id}/resolve`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        resolutions: [{ item_id: itemId, action, product_id: productId, quantity, remember }],
                    }),
                });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                this.shopperJob = await res.json();
                await this._syncCheckedGroceriesFromShopper(this.shopperJob);
                this.showToast(action === 'skip' ? 'Skipped item' : 'Added to Waitrose trolley');
            } catch (err) {
                console.error('Failed to resolve item:', err);
                this.showToast(`Failed to update item (${err.message})`);
            }
        },

        async syncWaitroseHistory() {
            this.isSyncingShopperHistory = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/history/sync?limit=30`, { method: 'POST' });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                const data = await res.json();
                this.showToast(`Synced ${data.orders_fetched} orders (${data.unique_products} products)`);
            } catch (err) {
                this.showToast(`History sync failed (${err.message})`);
            } finally {
                this.isSyncingShopperHistory = false;
            }
        },

        async confirmWaitroseAmendment() {
            const oid = this.shopperOrderContext?.order_id;
            if (!oid) return;
            if (!window.confirm(`Confirm and place amendment for Waitrose order #${oid}?`)) {
                return;
            }
            this.isPlacingWaitroseOrder = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/waitrose/orders/${encodeURIComponent(oid)}/place`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ confirm: true, paper_statement: false, delivery_note: '' }),
                });
                if (!res.ok) {
                    const errBody = await res.json().catch(() => ({}));
                    throw new Error(errBody.detail || `HTTP ${res.status}`);
                }
                this.showToast(`Confirmed amendment for Waitrose order #${oid}`);
                await this.fetchShopperOrderContext();
            } catch (err) {
                this.showToast(`Could not confirm amendment (${err.message})`);
            } finally {
                this.isPlacingWaitroseOrder = false;
            }
        }
    }));
});


