# leading line comment
# @rbs return: String
#: nodoc:
# @rbs! extend Foo
# zilant:disable all
=begin
Block comment preserving blank lines and CRLF bytes.

=end
def comment_target
  # inside line comment
  "ok" # trailing line comment
end
