#!/usr/bin/env python3
"""
Sync / Export Utility:
Export recipes and optimized photographs from the SQLite database to the
Nextcloud Cookbook filesystem layout (recipes/<name>/recipe.json, full.jpg, thumb.jpg)
and update catalog.json and RECIPES_INDEX.md.

Usage:
    python3 scripts/export_to_cookbook.py
"""

import sys
import json
import sqlite3
import shutil
from pathlib import Path

try:
    from PIL import Image
    HAS_PIL = True
except ImportError:
    HAS_PIL = False

PROJECT_ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(PROJECT_ROOT))

from scripts.import_recipe import sanitize_filename, generate_index

# Determine SQLite DB & Images directory
HOST_VOL_DIR = Path.home() / ".local/share/containers/storage/volumes/mealplanner_data/_data"
if (HOST_VOL_DIR / "mealplanner.db").exists():
    DB_PATH = HOST_VOL_DIR / "mealplanner.db"
    IMAGES_DIR = HOST_VOL_DIR / "images"
else:
    DB_PATH = PROJECT_ROOT / "data/mealplanner.db"
    IMAGES_DIR = PROJECT_ROOT / "data/images"

RECIPES_DIR = PROJECT_ROOT / "recipes"


def minutes_to_iso(minutes):
    if not minutes:
        return None
    return f"PT{int(minutes)}M"


def export_all():
    if not DB_PATH.exists():
        print(f"Error: Database not found at {DB_PATH}", file=sys.stderr)
        return

    print(f"Reading from database: {DB_PATH}")
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    cursor = conn.cursor()

    cursor.execute("SELECT * FROM recipes ORDER BY name ASC;")
    recipes = cursor.fetchall()
    print(f"Found {len(recipes)} recipes in SQLite.")

    exported = 0
    for r in recipes:
        recipe_dict = dict(r)
        name = recipe_dict.get("name") or recipe_dict["id"]
        folder_name = sanitize_filename(name)
        target_dir = RECIPES_DIR / folder_name
        target_dir.mkdir(parents=True, exist_ok=True)

        # Parse JSON columns
        ingredients = json.loads(recipe_dict.get("ingredients") or "[]")
        instructions = json.loads(recipe_dict.get("instructions") or "[]")
        nutrition = json.loads(recipe_dict.get("nutrition") or "{}")
        keywords = json.loads(recipe_dict.get("keywords") or "[]")

        cuisine = recipe_dict.get("recipe_cuisine") or ""
        cuisine_list = [c.strip() for c in cuisine.split(",") if c.strip()] if cuisine else []

        schema_recipe = {
            "@context": "http://schema.org",
            "@type": "Recipe",
            "name": name,
            "description": recipe_dict.get("description") or "",
            "prepTime": minutes_to_iso(recipe_dict.get("prep_time_minutes")),
            "cookTime": minutes_to_iso(recipe_dict.get("cook_time_minutes")),
            "totalTime": minutes_to_iso(recipe_dict.get("total_time_minutes")),
            "recipeYield": recipe_dict.get("recipe_yield") or 4,
            "recipeCategory": recipe_dict.get("recipe_category") or "Main",
            "recipeCuisine": cuisine_list,
            "recipeIngredient": ingredients,
            "recipeInstructions": instructions,
            "nutrition": nutrition,
            "keywords": keywords,
            "notes": recipe_dict.get("notes") or "",
            "dateCreated": recipe_dict.get("created_at"),
            "dateModified": recipe_dict.get("updated_at"),
            "url": recipe_dict.get("source_url") or "",
        }

        # Write recipe.json
        recipe_json_path = target_dir / "recipe.json"
        with open(recipe_json_path, "w", encoding="utf-8") as f:
            json.dump(schema_recipe, f, indent=2, ensure_ascii=False)

        # Copy image if exists
        img_filename = recipe_dict.get("image_filename")
        if img_filename and IMAGES_DIR.exists():
            src_img = IMAGES_DIR / img_filename
            if not src_img.exists():
                # Try finding versioned match
                stem = Path(img_filename).stem.split("_")[0]
                matches = list(IMAGES_DIR.glob(f"{stem}*.jpg"))
                if matches:
                    src_img = sorted(matches, key=lambda p: p.stat().st_mtime, reverse=True)[0]

            if src_img.exists():
                dest_full = target_dir / "full.jpg"
                shutil.copy2(src_img, dest_full)

                # Generate thumbnails if missing or outdated and PIL is available
                if HAS_PIL:
                    try:
                        with Image.open(dest_full) as img:
                            img_rgb = img.convert("RGB")
                            thumb = img_rgb.copy()
                            thumb.thumbnail((320, 320))
                            thumb.save(target_dir / "thumb.jpg", "JPEG", quality=85)
                            thumb16 = img_rgb.copy()
                            thumb16.resize((16, 16)).save(target_dir / "thumb16.jpg", "JPEG")
                    except Exception as e:
                        pass

        exported += 1

    print(f"Exported {exported} recipes to {RECIPES_DIR}.")
    generate_index(RECIPES_DIR, PROJECT_ROOT)
    print("✓ Updated catalog.json & RECIPES_INDEX.md")


if __name__ == "__main__":
    export_all()
