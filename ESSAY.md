In Hugo we use [tdewolff/minify](https://github.com/tdewolff/minify) for e.g. HTML output minification. There's a new [proposal/discussion](https://github.com/gohugoio/hugo/issues/15793) in Hugo's issue tracker about caching of repeated minified blocks of JSS/CSS/SVG. I understand that hashing some JS and read from a memory cache will be faster than repeating the minification, but it should not be that much faster.

So, it got me thinking about `tdewolff/minify` and why it may not be a perfect fit for the problem:

* It benchmarks itself on how well it compresses compared to other tools.
* It's actively developed, which on many levels are great, but it also frequently introduces subtle bugs when it tries to improve compression.
* It's a big and rather complex library.

My take on minification in Hugo is:

 For JS and CSS, Esbuild's `minify` (used in both `js.Build` and `css.Build` in Hugo) option does a much better job than `tdewolff/minify`. And minification of the rendered output (e.g. HTML, inline CSS/JS) is, considering how well gzip/brotli compression works, mostly about cosmetics. Getting the output pretty using Go's templates is incredibly hard to get right by hand, so having a minifier to make the output more compact.

 But given the requirements that _the goal is to get fast and decent compression using some very simple and safe rule sets_ (when in doubt, just leave it as-is).  This may be much harder than it sounds.
