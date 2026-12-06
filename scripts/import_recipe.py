#!/usr/bin/env python3
"""
Recipe Importer & Indexer for Nextcloud Cookbook format.

Usage:
    python3 scripts/import_recipe.py --url <URL>
    python3 scripts/import_recipe.py --reindex
"""

import os
import sys
import json
import re
import urllib.request
import urllib.parse
from datetime import datetime, timezone
from pathlib import Path

try:
    from PIL import Image
    HAS_PIL = True
except ImportError:
    HAS_PIL = False

SCRIPT_DIR = Path(__file__).parent.resolve()
ROOT_DIR = SCRIPT_DIR.parent
RECIPES_DIR = ROOT_DIR / "recipes"
if str(ROOT_DIR) not in sys.path:
    sys.path.insert(0, str(ROOT_DIR))

try:
    from app.services.recipe_service import get_recipe_tags, normalize_tags, canonicalize_category
except ImportError:
    def get_recipe_tags(raw, include_auto=True):
        kw = raw.get("keywords") or []
        return [kw] if isinstance(kw, str) else list(kw)
    def normalize_tags(raw):
        return [raw] if isinstance(raw, str) else list(raw)
    def canonicalize_category(raw_cat, recipe_name=""):
        return "Mains", []



def sanitize_filename(name: str) -> str:
    """Sanitize directory/file name for filesystem compatibility while matching Nextcloud style."""
    clean = re.sub(r'[\\/*?:"<>|]', "", name)
    clean = clean.strip()
    return clean[:120] if len(clean) > 120 else clean


def fetch_url(url: str) -> tuple[str, bytes]:
    """Fetch URL content with a standard user-agent."""
    req = urllib.request.Request(
        url,
        headers={
            "User-Agent": (
                "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
                "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
            ),
            "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8",
            "Accept-Language": "en-US,en;q=0.9",
        }
    )
    with urllib.request.urlopen(req, timeout=15) as response:
        raw_data = response.read()
        try:
            html = raw_data.decode("utf-8")
        except UnicodeDecodeError:
            html = raw_data.decode("latin-1", errors="ignore")
        return html, raw_data


def extract_schema_recipe(html: str) -> dict | None:
    """Extract schema.org Recipe JSON-LD from HTML string."""
    pattern = re.compile(
        r'<script[^>]+type=["\']application/ld\+json["\'][^>]*>(.*?)</script>',
        re.DOTALL | re.IGNORECASE
    )
    for match in pattern.finditer(html):
        try:
            content = match.group(1).strip()
            data = json.loads(content)
            
            def find_recipe(obj):
                if isinstance(obj, dict):
                    obj_type = obj.get("@type", "")
                    if obj_type == "Recipe" or (isinstance(obj_type, list) and "Recipe" in obj_type):
                        return obj
                    if "@graph" in obj and isinstance(obj["@graph"], list):
                        for item in obj["@graph"]:
                            res = find_recipe(item)
                            if res:
                                return res
                elif isinstance(obj, list):
                    for item in obj:
                        res = find_recipe(item)
                        if res:
                            return res
                return None
            
            recipe = find_recipe(data)
            if recipe:
                return recipe
        except Exception:
            continue
    return None


def clean_instruction_text(item) -> str:
    """Normalize recipe instruction steps into clean strings."""
    if isinstance(item, str):
        return item.strip()
    if isinstance(item, dict):
        if "text" in item:
            return item["text"].strip()
        if "itemListElement" in item:
            sub_items = [clean_instruction_text(sub) for sub in item["itemListElement"]]
            return " ".join([s for s in sub_items if s])
    return str(item).strip()


def normalize_recipe(raw: dict, source_url: str) -> dict:
    """Ensure Schema.org Recipe standard attributes conform to Nextcloud Cookbook structure."""
    now_iso = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+0000")
    
    name = raw.get("name", "Untitled Recipe").strip()
    
    # Authors
    author = raw.get("author", [])
    if isinstance(author, str):
        author = [{"@type": "Person", "name": author}]
    elif isinstance(author, dict):
        author = [author]
    
    # Image
    image = raw.get("image", "")
    if isinstance(image, list) and image:
        image = image[0]
    if isinstance(image, dict):
        image = image.get("url", "")
    
    # Instructions
    instructions_raw = raw.get("recipeInstructions", [])
    instructions = []
    if isinstance(instructions_raw, str):
        instructions = [s.strip() for s in instructions_raw.split("\n") if s.strip()]
    elif isinstance(instructions_raw, list):
        for item in instructions_raw:
            cleaned = clean_instruction_text(item)
            if cleaned:
                instructions.append(cleaned)
    
    # Ingredients
    ingredients = raw.get("recipeIngredient", [])
    if isinstance(ingredients, str):
        ingredients = [i.strip() for i in ingredients.split("\n") if i.strip()]
    
    # Cuisine
    cuisine = raw.get("recipeCuisine", [])
    if isinstance(cuisine, str):
        cuisine = [c.strip() for c in cuisine.split(",") if c.strip()]
        
    # Yield
    yield_raw = raw.get("recipeYield") or 4
    if isinstance(yield_raw, list):
        yield_val = yield_raw[0] if yield_raw else 4
    else:
        yield_val = yield_raw

    canonical_cat, extra_tags = canonicalize_category(raw.get("recipeCategory") or "Mains", recipe_name=name)
    tags = get_recipe_tags(raw, include_auto=True)
    for et in extra_tags:
        if et not in tags:
            tags.append(et)
    tags = normalize_tags(tags)

    recipe = {
        "@context": "http://schema.org",
        "@type": "Recipe",
        "name": name,
        "headline": raw.get("headline", name),
        "description": raw.get("description", ""),
        "author": author,
        "datePublished": raw.get("datePublished", now_iso),
        "dateModified": raw.get("dateModified", now_iso),
        "dateCreated": now_iso,
        "image": image,
        "prepTime": raw.get("prepTime") or None,
        "cookTime": raw.get("cookTime") or None,
        "totalTime": raw.get("totalTime") or None,
        "recipeYield": yield_val,
        "recipeCategory": canonical_cat,
        "recipeCuisine": cuisine,
        "recipeIngredient": ingredients,
        "recipeInstructions": instructions,
        "nutrition": raw.get("nutrition") or {},
        "aggregateRating": raw.get("aggregateRating") or None,
        "keywords": tags,
        "tool": raw.get("tool") or [],
        "url": source_url
    }
    return recipe


def save_images(image_url: str, target_dir: Path):
    """Download image and generate full.jpg, thumb.jpg, thumb16.jpg."""
    if not image_url:
        return
    
    try:
        req = urllib.request.Request(image_url, headers={"User-Agent": "Mozilla/5.0"})
        with urllib.request.urlopen(req, timeout=10) as resp:
            img_data = resp.read()
            
        full_path = target_dir / "full.jpg"
        full_path.write_bytes(img_data)
        
        if HAS_PIL:
            with Image.open(full_path) as img:
                img_rgb = img.convert("RGB")
                
                # Thumbnail (~320px)
                thumb = img_rgb.copy()
                thumb.thumbnail((320, 320))
                thumb.save(target_dir / "thumb.jpg", "JPEG", quality=85)
                
                # 16x16 thumbnail icon
                thumb16 = img_rgb.copy()
                thumb16.resize((16, 16)).save(target_dir / "thumb16.jpg", "JPEG")
        else:
            (target_dir / "thumb.jpg").write_bytes(img_data)
            (target_dir / "thumb16.jpg").write_bytes(img_data)
    except Exception as e:
        print(f"Warning: Could not download/process image ({e})", file=sys.stderr)


def import_from_url(url: str, output_base: Path = RECIPES_DIR) -> Path:
    """Import a recipe from URL and write Nextcloud Cookbook directory structure."""
    print(f"Fetching recipe from {url}...")
    html, raw_bytes = fetch_url(url)
    
    recipe_data = extract_schema_recipe(html)
    if not recipe_data:
        raise ValueError(f"Could not find schema.org/Recipe JSON-LD metadata on {url}")
    
    normalized = normalize_recipe(recipe_data, url)
    recipe_name = normalized["name"]
    folder_name = sanitize_filename(recipe_name)
    
    recipe_dir = output_base / folder_name
    recipe_dir.mkdir(parents=True, exist_ok=True)
    
    # Save recipe.json
    json_path = recipe_dir / "recipe.json"
    with open(json_path, "w", encoding="utf-8") as f:
        json.dump(normalized, f, indent=2, ensure_ascii=False)
        
    # Save import.html
    html_path = recipe_dir / "import.html"
    html_path.write_bytes(raw_bytes)
    
    # Save images
    if normalized.get("image"):
        save_images(normalized["image"], recipe_dir)
        
    print(f"✓ Successfully imported '{recipe_name}' into:\n  {recipe_dir}")
    return recipe_dir


def import_from_photo(photo_path_str: str, output_base: Path = RECIPES_DIR) -> Path:
    """Import a recipe from an image file (e.g. food packaging, cookbook) using Gemini."""
    photo_path = Path(photo_path_str).resolve()
    if not photo_path.exists():
        raise FileNotFoundError(f"Photo file not found: {photo_path}")

    print(f"Reading recipe from photo {photo_path.name} with Gemini...")
    sys.path.insert(0, str(ROOT_DIR))
    from app.services.gemini_service import extract_recipe_from_image_with_gemini, generate_hero_image_with_gemini

    img_bytes = photo_path.read_bytes()
    ext = photo_path.suffix.lower()
    mime = "image/png" if ext == ".png" else ("image/webp" if ext == ".webp" else "image/jpeg")

    recipe_data = extract_recipe_from_image_with_gemini(img_bytes, mime_type=mime)
    if not recipe_data or not recipe_data.get("name"):
        raise ValueError("Could not extract recipe details from the provided image.")

    normalized = normalize_recipe(recipe_data, f"file://{photo_path.name}")
    recipe_name = normalized["name"]
    folder_name = sanitize_filename(recipe_name)
    target_dir = output_base / folder_name
    target_dir.mkdir(parents=True, exist_ok=True)

    recipe_file = target_dir / "recipe.json"
    with open(recipe_file, "w", encoding="utf-8") as f:
        json.dump(normalized, f, indent=2, ensure_ascii=False)

    # Generate hero photo
    hero_bytes = None
    try:
        print("Generating AI hero photograph...")
        hero_bytes = generate_hero_image_with_gemini(recipe_data)
    except Exception as e:
        print(f"Hero generation failed ({e}), using uploaded photo as hero.")

    if not hero_bytes:
        hero_bytes = img_bytes

    # Save hero and thumbnails
    full_path = target_dir / "full.jpg"
    full_path.write_bytes(hero_bytes)
    if HAS_PIL:
        try:
            with Image.open(full_path) as img:
                img_rgb = img.convert("RGB")
                thumb = img_rgb.copy()
                thumb.thumbnail((320, 320))
                thumb.save(target_dir / "thumb.jpg", "JPEG", quality=85)
                thumb16 = img_rgb.copy()
                thumb16.resize((16, 16)).save(target_dir / "thumb16.jpg", "JPEG")
        except Exception as e:
            print(f"Warning: thumbnail generation failed: {e}")

    print(f"✓ Successfully imported '{recipe_name}' into:\n  {target_dir}")
    return target_dir


def generate_index(recipes_base: Path = RECIPES_DIR, root_base: Path = ROOT_DIR):
    """Scan all recipe subdirectories in recipes/ and generate RECIPES_INDEX.md and catalog.json."""
    recipes = []
    
    if not recipes_base.exists():
        print(f"Error: {recipes_base} does not exist.", file=sys.stderr)
        return
        
    for item in sorted(recipes_base.iterdir()):
        if item.is_dir() and not item.name.startswith("."):
            json_file = item / "recipe.json"
            if json_file.exists():
                try:
                    with open(json_file, "r", encoding="utf-8") as f:
                        data = json.load(f)
                        data["_folder"] = item.name
                        recipes.append(data)
                except Exception as e:
                    print(f"Error reading {json_file}: {e}", file=sys.stderr)
                    
    # Write catalog.json at root
    catalog_path = root_base / "catalog.json"
    with open(catalog_path, "w", encoding="utf-8") as f:
        json.dump(recipes, f, indent=2, ensure_ascii=False)
        
    # Write RECIPES_INDEX.md at root
    index_md = root_base / "RECIPES_INDEX.md"
    lines = [
        "# Recipe Collection Catalog",
        f"\nTotal recipes: **{len(recipes)}**\n",
        "| Recipe Name | Category | Cuisine | Tags | Prep/Cook Time | Servings | Source |",
        "| :--- | :--- | :--- | :--- | :--- | :--- | :--- |"
    ]
    
    for r in recipes:
        name = r.get("name", r.get("_folder"))
        category = r.get("recipeCategory") or "-"
        if isinstance(category, list):
            category = ", ".join(category)
        cuisine = r.get("recipeCuisine") or "-"
        if isinstance(cuisine, list):
            cuisine = ", ".join(cuisine)

        tags_raw = r.get("keywords") or []
        if isinstance(tags_raw, list):
            tags_str = ", ".join(tags_raw)
        else:
            tags_str = str(tags_raw)
        tags_str = tags_str if tags_str else "-"
        
        times = []
        if r.get("prepTime"):
            times.append(f"Prep: {r['prepTime'].replace('PT', '').replace('0H', '').replace('M0S', 'm')}")
        if r.get("cookTime"):
            times.append(f"Cook: {r['cookTime'].replace('PT', '').replace('0H', '').replace('M0S', 'm')}")
        time_str = " / ".join(times) if times else (r.get("totalTime") or "-")
        
        servings = str(r.get("recipeYield") or "-")
        url = r.get("url") or ""
        source = f"[Link]({url})" if url else "-"
        folder_link = f"[{name}](./recipes/{urllib.parse.quote(r['_folder'])})"
        
        lines.append(f"| {folder_link} | {category} | {cuisine} | {tags_str} | {time_str} | {servings} | {source} |")
        
    index_md.write_text("\n".join(lines), encoding="utf-8")
    print(f"✓ Re-indexed {len(recipes)} recipes into RECIPES_INDEX.md and catalog.json")


def auto_tag_all_files(recipes_base: Path = RECIPES_DIR, root_base: Path = ROOT_DIR):
    """Scan all recipe.json files in recipes/, apply canonical categories and auto-tags, write back and reindex."""
    if not recipes_base.exists():
        print(f"Error: {recipes_base} does not exist.", file=sys.stderr)
        return
    count = 0
    for item in sorted(recipes_base.iterdir()):
        if item.is_dir() and not item.name.startswith("."):
            json_file = item / "recipe.json"
            if json_file.exists():
                try:
                    with open(json_file, "r", encoding="utf-8") as f:
                        data = json.load(f)
                    
                    canonical_cat, extra_tags = canonicalize_category(data.get("recipeCategory") or "", recipe_name=data.get("name", ""))
                    tags = get_recipe_tags(data, include_auto=True)
                    for et in extra_tags:
                        if et not in tags:
                            tags.append(et)
                    tags = normalize_tags(tags)

                    changed = False
                    if data.get("recipeCategory") != canonical_cat:
                        data["recipeCategory"] = canonical_cat
                        changed = True
                    if tags != data.get("keywords"):
                        data["keywords"] = tags
                        changed = True

                    if changed:
                        with open(json_file, "w", encoding="utf-8") as f:
                            json.dump(data, f, indent=2, ensure_ascii=False)
                        count += 1
                except Exception as e:
                    print(f"Error updating {json_file}: {e}", file=sys.stderr)
    print(f"✓ Canonicalized categories and auto-tagged {count} recipe files in {recipes_base}")
    generate_index(recipes_base, root_base)



if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "--reindex":
        generate_index()
    elif len(sys.argv) > 1 and sys.argv[1] == "--auto-tag-all":
        auto_tag_all_files()
    elif len(sys.argv) > 2 and sys.argv[1] == "--url":
        import_from_url(sys.argv[2])
        generate_index()
    elif len(sys.argv) > 2 and sys.argv[1] == "--photo":
        import_from_photo(sys.argv[2])
        generate_index()
    else:
        print("Usage:")
        print("  python3 scripts/import_recipe.py --url <URL>        # Import recipe from URL")
        print("  python3 scripts/import_recipe.py --photo <IMAGE>    # Import recipe from photo")
        print("  python3 scripts/import_recipe.py --reindex          # Regenerate index catalog")
        print("  python3 scripts/import_recipe.py --auto-tag-all     # Auto-tag all recipes and regenerate index")
