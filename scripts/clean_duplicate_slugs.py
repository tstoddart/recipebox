#!/usr/bin/env python3
"""Clean up duplicate hex-suffixed recipes in SQLite database and rename associated image files."""
import sqlite3
import os
from pathlib import Path

DATA_DIR = Path(os.getenv("DATA_DIR", "/data"))
DB_PATH = DATA_DIR / "mealplanner.db"
IMAGES_DIR = DATA_DIR / "images"

def main():
    if not DB_PATH.exists():
        print(f"Database not found at {DB_PATH}")
        return

    conn = sqlite3.connect(str(DB_PATH))
    conn.row_factory = sqlite3.Row
    cursor = conn.cursor()

    # 1. Rename 'broccoli-stilton-quiche-4ed807' -> 'broccoli-stilton-quiche'
    old_id = "broccoli-stilton-quiche-4ed807"
    new_id = "broccoli-stilton-quiche"

    cursor.execute("SELECT * FROM recipes WHERE id = ?;", (old_id,))
    row = cursor.fetchone()
    if row:
        print(f"Normalizing '{old_id}' -> '{new_id}'...")
        cursor.execute("SELECT id FROM recipes WHERE id = ?;", (new_id,))
        if not cursor.fetchone():
            old_img = row["image_filename"] or ""
            new_img = old_img.replace(old_id, new_id) if old_img else ""

            # Rename image files on disk
            if old_img and (IMAGES_DIR / old_img).exists():
                (IMAGES_DIR / old_img).rename(IMAGES_DIR / new_img)
                old_thumb = old_img.replace(".jpg", "_thumb.jpg")
                new_thumb = new_img.replace(".jpg", "_thumb.jpg")
                if (IMAGES_DIR / old_thumb).exists():
                    (IMAGES_DIR / old_thumb).rename(IMAGES_DIR / new_thumb)
                print(f"Renamed images: {old_img} -> {new_img}")

            # Temporarily disable foreign keys to update primary key
            cursor.execute("PRAGMA foreign_keys = OFF;")
            cursor.execute("UPDATE recipes SET id = ?, image_filename = ? WHERE id = ?;", (new_id, new_img, old_id))
            cursor.execute("UPDATE meal_plan SET recipe_id = ? WHERE recipe_id = ?;", (new_id, old_id))
            cursor.execute("PRAGMA foreign_keys = ON;")
            conn.commit()
            print("Successfully normalized broccoli-stilton-quiche!")
        else:
            print(f"Destination ID '{new_id}' already exists.")

    # 2. Clean duplicate 'sweet-potato-minced-beef-cottage-cheese-bowl-a6cab5'
    dup_id = "sweet-potato-minced-beef-cottage-cheese-bowl-a6cab5"
    cursor.execute("SELECT * FROM recipes WHERE id = ?;", (dup_id,))
    dup_row = cursor.fetchone()
    if dup_row:
        print(f"Removing duplicate recipe '{dup_id}'...")
        dup_img = dup_row["image_filename"] or ""
        if dup_img and (IMAGES_DIR / dup_img).exists():
            try:
                (IMAGES_DIR / dup_img).unlink()
                thumb = dup_img.replace(".jpg", "_thumb.jpg")
                if (IMAGES_DIR / thumb).exists():
                    (IMAGES_DIR / thumb).unlink()
            except Exception as e:
                print(f"Could not delete image: {e}")
        cursor.execute("DELETE FROM recipes WHERE id = ?;", (dup_id,))
        conn.commit()
        print(f"Successfully removed duplicate '{dup_id}'!")

    conn.close()
    print("Done cleaning duplicates.")

if __name__ == "__main__":
    main()
