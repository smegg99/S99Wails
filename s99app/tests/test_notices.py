# s99app/tests/test_notices.py
import importlib.util
import json
import os
import sys
import tempfile
import unittest
from pathlib import Path

SPEC = importlib.util.spec_from_file_location('notices', Path(os.environ['S99APP_DIR'], 'scripts/notices.py'))
notices = importlib.util.module_from_spec(SPEC)
# dataclasses look their module up by name.
sys.modules['notices'] = notices
SPEC.loader.exec_module(notices)

MIT = ('Copyright (c) 2026 Someone\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\n'
       'of this software and associated documentation files')
APACHE_FULL = 'Apache License\nVersion 2.0, January 2004\n\nTERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION'
APACHE_NAMED = 'Icons: licensed under the Apache License, Version 2.0 (https://www.apache.org/licenses/LICENSE-2.0)'


def write(path: Path, text: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding='utf-8')
    return path


def package(root: Path, name: str, version: str = '1.0.0', license: str = 'MIT', files: dict | None = None) -> Path:
    write(root / 'package.json', json.dumps({'name': name, 'version': version, 'license': license}))
    for file_name, text in (files if files is not None else {'LICENSE': MIT}).items():
        write(root / file_name, text)
    return root


class LicenseFileTests(unittest.TestCase):
    def test_license_files_are_found_license_first_and_sources_are_ignored(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in ['PATENTS', 'NOTICE.txt', 'LICENSE.md', 'COPYING.LESSER', 'license_test.go', 'licenses.go',
                         'LICENSE-APACHE', 'README.md', 'OFL.txt']:
                write(root / name, name)
            self.assertEqual([name for name, _ in notices.license_files(root)],
                             ['LICENSE-APACHE', 'LICENSE.md', 'COPYING.LESSER', 'OFL.txt', 'NOTICE.txt', 'PATENTS'])

    def test_texts_are_normalized_so_the_same_license_is_printed_once(self):
        self.assertEqual(notices.normalize('\r\n\nline one  \r\nline two\t\n\n'), 'line one\nline two')

    def test_latin1_license_files_are_read_without_loss(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'LICENSE'
            path.write_bytes('Copyright (c) José'.encode('latin-1'))
            self.assertEqual(notices.read_text(path), 'Copyright (c) José')

    def test_common_licenses_are_named(self):
        cases = {
            MIT: 'MIT',
            APACHE_FULL: 'Apache-2.0',
            'Redistribution and use in source and binary forms ... Neither the name of Google': 'BSD-3-Clause',
            'Redistribution and use in source and binary forms, with or without modification': 'BSD-2-Clause',
            'Permission to use, copy, modify, and/or distribute this software for any purpose': 'ISC',
            'Mozilla Public License Version 2.0': 'MPL-2.0',
            'SIL OPEN FONT LICENSE Version 1.1 - 26 February 2007': 'OFL-1.1',
            'All rights reserved.': 'see text',
        }
        for text, name in cases.items():
            with self.subTest(name=name):
                self.assertEqual(notices.classify(text), name)

    def test_a_text_under_two_licenses_names_both_and_the_font_license_is_not_mit(self):
        yaml = 'This project is covered by two different licenses: MIT and Apache.\n\n' + MIT + \
            '\n\nLicensed under the Apache License, Version 2.0 (the "License")'
        self.assertEqual(notices.classify(yaml), 'MIT AND Apache-2.0')
        ofl = ('SIL OPEN FONT LICENSE Version 1.1\nPermission is hereby granted, free of charge, to any person '
               'obtaining a copy of the Font Software')
        self.assertEqual(notices.classify(ofl), 'OFL-1.1')
        self.assertEqual(notices.license_names('(MIT OR Apache-2.0)'), ['MIT', 'Apache-2.0'])

    def test_a_declared_spdx_expression_wins_so_a_choice_of_licenses_is_not_read_as_both(self):
        toast = ('This project is dual-licensed under the UNLICENSE or\nthe MIT license with the SPDX identifier:\n\n'
                 'SPDX-License-Identifier: Unlicense OR MIT\n\n' + MIT +
                 '\n\nThis is free and unencumbered software released into the public domain.')
        self.assertEqual(notices.classify(toast), 'Unlicense OR MIT')
        two = 'SPDX-License-Identifier: MIT OR Apache-2.0\n' + MIT + '\n  SPDX-License-Identifier: BSD-3-Clause \n'
        self.assertEqual(notices.classify(two), '(MIT OR Apache-2.0) AND BSD-3-Clause')


class GoListTests(unittest.TestCase):
    def test_standard_library_modules_and_local_replacements_are_read(self):
        text = '\n'.join([
            'std',
            '',
            'golang.org/x/sys\tv0.49.0\t/cache/golang.org/x/sys@v0.49.0\t',
            'example.com/engine\tv0.0.0\t/repos/Engine\t../Engine',
            'std',
        ])
        uses_std, modules = notices.parse_go_list(text)
        self.assertTrue(uses_std)
        self.assertEqual(modules['golang.org/x/sys'], {'version': 'v0.49.0', 'dir': '/cache/golang.org/x/sys@v0.49.0', 'replace': ''})
        self.assertEqual(modules['example.com/engine']['replace'], '../Engine')


class BundleTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.root = Path(self.directory.name)
        self.repo = self.root / 'repo'
        self.store = self.repo / 'frontend/node_modules/.pnpm'

    def tearDown(self):
        self.directory.cleanup()

    def test_package_root_takes_the_innermost_node_modules_and_scopes(self):
        path = Path('/r/node_modules/.pnpm/vue@3/node_modules/@vue/shared/dist/shared.js')
        self.assertEqual(notices.package_root(path), Path('/r/node_modules/.pnpm/vue@3/node_modules/@vue/shared'))
        self.assertEqual(notices.package_root(Path('/r/node_modules/ufo/dist/index.mjs')), Path('/r/node_modules/ufo'))

    def test_bundle_maps_modules_assets_and_helpers_to_packages_and_skips_own_files(self):
        vue = package(self.store / 'vue@3/node_modules/vue', 'vue')
        vite = package(self.store / 'vite@8/node_modules/vite', 'vite')
        layer = package(self.root / 'S99AB', '@smegg99/s99ab')
        write(layer / 'web/src/assets/fonts/OFL.txt', 'SIL OPEN FONT LICENSE Version 1.1')
        sources = {
            'virtual': {'\0vite/': str(vite)},
            'modules': [
                str(vue / 'dist/vue.mjs'),
                '\0vite/preload-helper.js',
                str(self.repo / 'frontend/app/app.vue'),
                str(self.repo / 'assets/smegg99-wordmark.svg') + '?raw',
                str(layer / 'web/src/components/Ui.vue') + '?vue&type=style',
            ],
            'assets': [
                str(layer / 'web/src/assets/fonts/overpass-latin-wght-normal.woff2'),
                str(layer / 'web/src/assets/fonts/overpass-cyrillic-wght-normal.woff2'),
                str(self.repo / 'frontend/app/pages/index.vue'),
            ],
        }
        roots, fonts = notices.bundle_packages(sources, self.repo)
        self.assertEqual([notices.package_name(root) for root in roots], ['@smegg99/s99ab', 'vite', 'vue'])
        self.assertEqual([(font.directory, font.names) for font in fonts],
                         [('web/src/assets/fonts', ['overpass-cyrillic-wght-normal.woff2', 'overpass-latin-wght-normal.woff2'])])

    def test_an_unknown_module_without_a_file_fails(self):
        sources = {'virtual': {}, 'modules': ['\0some-plugin:helper'], 'assets': []}
        with self.assertRaisesRegex(notices.Failure, 'names no file'):
            notices.bundle_packages(sources, self.repo)

    def test_a_package_without_a_license_file_fails_unless_another_component_covers_it(self):
        bare = package(self.store / 'bare@1/node_modules/bare', 'bare', files={})
        with self.assertRaisesRegex(notices.Failure, 'bare 1.0.0 has no license file'):
            notices.npm_components([bare], [], [])
        runtime = package(self.store / 'runtime@3/node_modules/@wailsio/runtime', '@wailsio/runtime', '3.0.0', files={})
        wails = notices.Component('go', 'github.com/wailsapp/wails/v3', 'v3.0.0', 'MIT', 'Linux', [('LICENSE', MIT)])
        packages, _ = notices.npm_components([runtime], [], [wails])
        self.assertEqual(packages[0].files, [('LICENSE', MIT)])
        self.assertIn('github.com/wailsapp/wails/v3 v3.0.0', packages[0].note)

    def test_fonts_take_the_license_beside_them_before_the_package_license(self):
        layer = package(self.root / 'S99AB', '@smegg99/s99ab')
        write(layer / 'fonts/OFL.txt', 'SIL OPEN FONT LICENSE Version 1.1')
        write(layer / 'fonts/a.woff2', 'font')
        icons = package(self.store / 'font@7/node_modules/@mdi/font', '@mdi/font', '7.4.47', 'Apache-2.0', {'LICENSE': APACHE_NAMED})
        write(icons / 'fonts/icons.woff2', 'font')
        fonts = [notices.FontSet(layer, 'fonts', ['a.woff2']), notices.FontSet(icons, 'fonts', ['icons.woff2'])]
        _, components = notices.npm_components([], fonts, [])
        self.assertEqual([(c.license, c.files[0][0]) for c in components], [('OFL-1.1', 'OFL.txt'), ('Apache-2.0', 'LICENSE')])


class RenderTests(unittest.TestCase):
    def test_identical_texts_print_once_and_named_apache_points_to_full_terms(self):
        go = [
            notices.Component('go', 'example.com/a', 'v1.0.0', 'MIT', 'Linux and Windows', [('LICENSE', MIT)]),
            notices.Component('go', 'example.com/b', 'v2.0.0', 'MIT', 'Windows', [('LICENSE', MIT)]),
            notices.Component('go', 'example.com/full', 'v1.0.0', 'Apache-2.0', 'Linux', [('LICENSE', APACHE_FULL)]),
        ]
        npm = [notices.Component('npm', '@mdi/font', '7.4.47', 'Apache-2.0', '', [('LICENSE', APACHE_NAMED)])]
        unlicensed = [notices.Component('go', 'example.com/engine', '../Engine', '', 'Linux')]
        text = notices.render(go, npm, [], unlicensed)
        self.assertEqual(text.count(MIT), 1)
        self.assertIn('- example.com/b v2.0.0: MIT; Windows; text T1', text)
        self.assertIn('T1: LICENSE of example.com/a v1.0.0, example.com/b v2.0.0', text)
        self.assertIn('- @mdi/font 7.4.47: Apache-2.0; text T3 (the full Apache-2.0 terms it names are T2)', text)
        self.assertIn('- example.com/engine (../Engine): Linux', text)
        self.assertEqual(text, notices.render(go, npm, [], unlicensed))

    def test_each_license_of_a_compound_entry_that_names_apache_points_to_its_full_terms(self):
        full = notices.Component('go', 'example.com/full', 'v1.0.0', 'Apache-2.0', 'Linux', [('LICENSE', APACHE_FULL)])
        both = notices.Component('go', 'example.com/yaml', 'v3.0.0', 'MIT AND Apache-2.0', 'Linux',
                                 [('LICENSE', MIT + '\n' + APACHE_NAMED)])
        text = notices.render([full, both], [], [], [])
        self.assertIn('- example.com/yaml v3.0.0: MIT AND Apache-2.0; Linux; text T2 (the full Apache-2.0 terms it names are T1)',
                      text)

    def test_named_apache_without_full_terms_anywhere_fails(self):
        npm = [notices.Component('npm', '@mdi/font', '7.4.47', 'Apache-2.0', '', [('LICENSE', APACHE_NAMED)])]
        with self.assertRaisesRegex(notices.Failure, 'whose full text no listed component carries'):
            notices.render([], npm, [], [])


if __name__ == '__main__':
    unittest.main()
